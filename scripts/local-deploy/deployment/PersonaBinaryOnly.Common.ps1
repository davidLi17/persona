#Requires -Version 7.0

function Get-PersonaLayout {
    $local = 'C:\Users\Administrator\AppData\Local\PersonaLocal'
    $node = 'C:\Users\Administrator\.persona'
    [pscustomobject]@{
        HubExe = 'E:\tools\persona-local\bin\personad.exe'
        NodeExe = Join-Path $node 'bin\personad.exe'
        LinkExe = Join-Path $node 'bin\persona-link.exe'
        SupervisorExe = Join-Path $node 'bin\persona-link-service.exe'
        HubWork = $local
        HubHome = Join-Path $local 'hub'
        NodeHome = $node
        Status = Join-Path $node 'link.status.json'
        OutLog = Join-Path $local 'hub-out.log'
        ErrLog = Join-Path $local 'hub-error.log'
        HubPort = 18660
        ExtraHubPorts = @(18662)
        LockName = 'Global\PersonaBinaryOnly-Administrator-18660'
        ReadySeconds = 90
    }
}

function Invoke-WithPersonaLock($Layout, [scriptblock]$Action) {
    $mutex = [Threading.Mutex]::new($false, $Layout.LockName)
    $held = $false
    try {
        try { $held = $mutex.WaitOne(0) }
        catch [Threading.AbandonedMutexException] { $held = $true }
        if (!$held) { throw 'Another Persona binary operation is running.' }
        & $Action
    } finally {
        if ($held) { $mutex.ReleaseMutex() }
        $mutex.Dispose()
    }
}

function Get-PersonaFile([string]$Path) {
    $item = Get-Item -LiteralPath $Path -Force -ErrorAction Stop
    if ($item.PSIsContainer -or !$item.Length -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
        throw "Expected a regular nonempty file: $Path"
    }
    $item
}

function Assert-PersonaHash([string]$Path, [string]$Hash, [long]$Bytes = 0) {
    $item = Get-PersonaFile $Path
    if ($Hash -cnotmatch '^[0-9A-Fa-f]{64}$' -or ($Bytes -gt 0 -and $item.Length -ne $Bytes) -or
        (Get-FileHash -LiteralPath $item.FullName -Algorithm SHA256).Hash -ne $Hash) {
        throw "SHA-256 or size mismatch: $Path"
    }
}

function Read-PersonaBackup($Layout, [string]$Directory) {
    $root = (Get-Item -LiteralPath $Directory -Force).FullName
    $manifestFile = Get-PersonaFile (Join-Path $root 'backup-manifest.json')
    $manifest = Get-Content -LiteralPath $manifestFile.FullName -Encoding UTF8 -Raw | ConvertFrom-Json
    Assert-PersonaBuildIdentity $manifest
    $records = @(
        [pscustomobject]@{ Entry = $manifest.hub; Target = $Layout.HubExe; BackupName = 'hub-personad.exe' }
        [pscustomobject]@{ Entry = $manifest.node; Target = $Layout.NodeExe; BackupName = 'node-personad.exe' }
        [pscustomobject]@{ Entry = $manifest.link; Target = $Layout.LinkExe; BackupName = 'persona-link.exe' }
        [pscustomobject]@{ Entry = $manifest.supervisor; Target = $Layout.SupervisorExe; BackupName = 'persona-link-service.exe' }
    )
    foreach ($record in $records) {
        $entry = $record.Entry
        if ($entry.originalPath -ne $record.Target -or $entry.backupFile -cne $record.BackupName -or [long]$entry.bytes -le 0) {
            throw "Invalid backup manifest entry: $($record.Target)"
        }
        $source = $record.Target
        if ($record.BackupName) { $source = Join-Path $root $record.BackupName }
        Assert-PersonaHash $source $entry.sha256 $entry.bytes
        if ($record.Target -in @($Layout.LinkExe, $Layout.SupervisorExe)) {
            Assert-PersonaHash $record.Target $entry.sha256 $entry.bytes
        }
    }
    $manifest
}

function Read-PersonaStage($Layout, [string]$StagedExe) {
    $exe = Get-PersonaFile $StagedExe
    $manifestFile = Get-PersonaFile (Join-Path $exe.DirectoryName 'manifest.json')
    $m = Get-Content -LiteralPath $manifestFile.FullName -Encoding UTF8 -Raw | ConvertFrom-Json
    # Older local build manifests omitted schema/file; normalize those fields in memory only.
    if (!$m.PSObject.Properties['schema']) { $m | Add-Member NoteProperty schema 1 }
    if (!$m.PSObject.Properties['file']) { $m | Add-Member NoteProperty file $exe.Name }
    Assert-PersonaBuildIdentity $m
    if ($m.file -cne $exe.Name -or $m.channel -cne 'release' -or [long]$m.bytes -le 0) {
        throw 'Staging manifest schema or build identity is invalid.'
    }
    # baseline/base_commit are source provenance, not the currently installed runtime.
    # Runtime preflight checks installed files and health against the selected backup.
    if ($exe.FullName -in @($Layout.HubExe, $Layout.NodeExe, $Layout.LinkExe, $Layout.SupervisorExe)) {
        throw 'The staged program must be a separate file.'
    }
    Assert-PersonaHash $exe.FullName $m.sha256 $m.bytes
    $m
}

function Get-PersonaArguments($Process) {
    $match = [regex]::Match([string]$Process.CommandLine, '^\s*(?:"[^"]+"|.+?\.exe)(?:\s+(?<args>.*)|$)',
        [Text.RegularExpressions.RegexOptions]::IgnoreCase)
    $match.Groups['args'].Value.Trim()
}

function Get-PersonaProcessRole($Layout, $Process) {
    $path = $Process.ExecutablePath
    if ($Process.Name -in @('frpc.exe', 'postgres.exe', 'herdr.exe')) { return 'protected' }
    $argsText = Get-PersonaArguments $Process
    if ($Process.Name -eq 'personad.exe' -and $argsText -match '^mcp(?:\s|$)') { return 'protected' }
    if ($path -eq $Layout.HubExe -and $argsText -match '^hub\s+run$') { return 'hub' }
    if ($path -eq $Layout.HubExe -and $argsText -match '^assistant(?:\s|$)') { return 'assistant' }
    if ($path -eq $Layout.NodeExe -and $argsText -match '^node\s+--attach\s+--supervised$') { return 'node' }
    if ($path -eq $Layout.SupervisorExe -and $argsText -match '^supervise$') { return 'supervisor' }
    if ($path -eq $Layout.LinkExe -and $argsText -match '^run\s+--log\s+("[^"]+"|\S+)$') { return 'link' }
}

function Get-PersonaInventory($Layout) {
    $filter = "Name='personad.exe' OR Name='persona-link-service.exe' OR Name='persona-link.exe' OR Name='frpc.exe' OR Name='postgres.exe' OR Name='herdr.exe'"
    if ($Layout.ProcessRoot) {
        $prefix = ($Layout.ProcessRoot.TrimEnd('\') + '\').Replace('\', '\\').Replace("'", "\'")
        $filter = "($filter) AND ExecutablePath LIKE '$prefix%'"
    }
    foreach ($proc in Get-CimInstance Win32_Process -Filter $filter) {
        $role = Get-PersonaProcessRole $Layout $proc
        if ($role) {
            [pscustomobject]@{
                Role = $role; Pid = [int]$proc.ProcessId; ParentPid = [int]$proc.ParentProcessId
                Created = $proc.CreationDate; Path = $proc.ExecutablePath; Name = $proc.Name
            }
        }
    }
}

function Select-PersonaProcess($Inventory, [string]$Role, $Parent = $null, [switch]$Required) {
    $found = @($Inventory | Where-Object Role -eq $Role)
    if ($found.Count -gt 1) { throw "Multiple $Role processes matched the expected identity." }
    if ($Required -and !$found.Count) { throw "No verified $Role process was found." }
    if ($found.Count -eq 1) {
        if ($Role -in @('assistant', 'node', 'link') -and
            (!$Parent -or $found[0].ParentPid -ne $Parent.Pid -or $found[0].Created -lt $Parent.Created)) {
            throw "Cannot verify parent of $Role PID $($found[0].Pid)."
        }
        $found[0]
    }
}

function Assert-PersonaProtected($Before, $After) {
    # Only long-lived services are pinned: frpc, herdr and the PostgreSQL postmaster. PostgreSQL backends are
    # per-connection children that are replaced whenever the Hub reconnects, and MCP helpers belong to agent turns.
    $postgresPids = @($Before | Where-Object Name -eq 'postgres.exe' | ForEach-Object Pid)
    foreach ($old in $Before | Where-Object Role -eq 'protected') {
        if ($old.Name -eq 'personad.exe') { continue }
        if ($old.Name -eq 'postgres.exe' -and $postgresPids -contains $old.ParentPid) { continue }
        $same = $After | Where-Object {
            $_.Role -eq 'protected' -and $_.Pid -eq $old.Pid -and $_.Created -eq $old.Created -and $_.Path -eq $old.Path
        }
        if (!$same) { throw "Protected process changed: $($old.Name) PID $($old.Pid)." }
    }
}

function Test-PersonaPid($Identity, $Current) {
    $Current -and $Current.ProcessId -eq $Identity.Pid -and $Current.CreationDate -eq $Identity.Created -and
        $Current.ExecutablePath -eq $Identity.Path -and $Current.ParentProcessId -eq $Identity.ParentPid
}

function Stop-PersonaIdentity($Layout, $Identity, [int]$WaitMilliseconds = 0) {
    if (!$Identity) { return }
    if ($Identity.Role -notin @('supervisor', 'node', 'link', 'hub', 'assistant')) {
        throw "Process role cannot be stopped: $($Identity.Role)"
    }
    $current = Get-CimInstance Win32_Process -Filter "ProcessId=$($Identity.Pid)"
    if (!(Test-PersonaPid $Identity $current)) { return }
    $handle = Get-Process -Id $Identity.Pid -ErrorAction SilentlyContinue
    if (!$handle) { return }
    try {
        # Opening the handle pins the exact process object across the final CIM check.
        $null = $handle.Handle
        if ($handle.WaitForExit($WaitMilliseconds)) { return }
        $current = Get-CimInstance Win32_Process -Filter "ProcessId=$($Identity.Pid)"
        if (!(Test-PersonaPid $Identity $current) -or (Get-PersonaProcessRole $Layout $current) -ne $Identity.Role) {
            throw "Cannot reconfirm $($Identity.Role) PID $($Identity.Pid)."
        }
        if (!$handle.HasExited) { $handle.Kill() }
        if (!$handle.WaitForExit(10000)) { throw "PID $($Identity.Pid) did not exit." }
        Write-Host "Stopped $($Identity.Role) PID $($Identity.Pid)"
    } catch [InvalidOperationException] {
        if (!$handle.HasExited) { throw }
    } finally { $handle.Dispose() }
}

function Get-PersonaServices($Inventory, [switch]$Required) {
    $hub = Select-PersonaProcess $Inventory 'hub' -Required:$Required
    $supervisor = Select-PersonaProcess $Inventory 'supervisor' -Required:$Required
    [pscustomobject]@{
        Hub = $hub; Supervisor = $supervisor
        Node = Select-PersonaProcess $Inventory 'node' $supervisor -Required:$Required
        Link = Select-PersonaProcess $Inventory 'link' $supervisor -Required:$Required
        Assistant = Select-PersonaProcess $Inventory 'assistant' $hub
    }
}

function Assert-PersonaPortOwnership($Layout, $Hub) {
    $ports = @($Layout.HubPort) + @($Layout.ExtraHubPorts)
    # Enumerating listening sockets avoids treating a CIM/permission error as a free port.
    $listeners = @(Get-NetTCPConnection -State Listen -ErrorAction Stop | Where-Object LocalPort -in $ports)
    foreach ($listener in $listeners) {
        if (!$Hub -or $listener.OwningProcess -ne $Hub.Pid) {
            throw "Unexpected listener on port $($listener.LocalPort), PID $($listener.OwningProcess)."
        }
    }
    $listeners
}

function Stop-PersonaServices($Layout, $Services) {
    Stop-PersonaIdentity $Layout $Services.Supervisor
    Stop-PersonaIdentity $Layout $Services.Node 4000
    Stop-PersonaIdentity $Layout $Services.Link 4000
    # Refresh the Hub's children just before stopping the Hub.
    $inventory = @(Get-PersonaInventory $Layout)
    $live = Get-PersonaServices $inventory
    if ($live.Supervisor -or $live.Node -or $live.Link -or
        ($live.Hub -and (!$Services.Hub -or $live.Hub.Pid -ne $Services.Hub.Pid -or $live.Hub.Created -ne $Services.Hub.Created))) {
        throw 'Persona process ownership changed while stopping services.'
    }
    Stop-PersonaIdentity $Layout $live.Hub
    Stop-PersonaIdentity $Layout $live.Assistant 4000
    $remaining = Get-PersonaServices @(Get-PersonaInventory $Layout)
    if ($remaining.Hub -or $remaining.Supervisor) { throw 'A Persona parent process reappeared during shutdown.' }
    $null = Assert-PersonaPortOwnership $Layout $null
}

function New-PersonaSwap([string]$Source, [string]$Target, $Entry) {
    $nonce = [DateTime]::UtcNow.ToString('yyyyMMddHHmmss') + '-' + [guid]::NewGuid().ToString('N').Substring(0,12)
    [pscustomobject]@{
        Source = $Source; Target = $Target; Entry = $Entry
        Pending = "$Target.pending-$nonce"; Previous = "$Target.prev-$nonce"
        OldMoved = $false; NewMoved = $false
    }
}

function Initialize-PersonaSwaps($Swaps) {
    foreach ($swap in $Swaps) {
        [IO.File]::Copy($swap.Source, $swap.Pending, $false)
        Assert-PersonaHash $swap.Pending $swap.Entry.sha256 $swap.Entry.bytes
    }
}

function Clear-PersonaPending($Swaps) {
    foreach ($swap in $Swaps) {
        if ([IO.File]::Exists($swap.Pending)) { [IO.File]::Delete($swap.Pending) }
    }
}

function Invoke-PersonaSwaps($Swaps, [switch]$AllowMissing) {
    try {
        foreach ($swap in $Swaps) {
            if ([IO.File]::Exists($swap.Target)) {
                $null = Get-PersonaFile $swap.Target
                [IO.File]::Move($swap.Target, $swap.Previous)
                $swap.OldMoved = $true
            } elseif (!$AllowMissing) { throw "Destination disappeared: $($swap.Target)" }
            [IO.File]::Move($swap.Pending, $swap.Target)
            $swap.NewMoved = $true
            Assert-PersonaHash $swap.Target $swap.Entry.sha256 $swap.Entry.bytes
        }
    } catch {
        $failure = $_.Exception.Message
        $errors = @()
        for ($index = $Swaps.Count - 1; $index -ge 0; $index--) {
            $swap = $Swaps[$index]
            try {
                if ($swap.NewMoved) { [IO.File]::Move($swap.Target, $swap.Pending) }
                if ($swap.OldMoved) { [IO.File]::Move($swap.Previous, $swap.Target) }
            } catch { $errors += "$($swap.Target): $($_.Exception.Message)" }
        }
        if ($errors.Count) { throw "Binary replacement failed: $failure. File rollback errors: $($errors -join ' | ')" }
        throw "Binary replacement failed and prior paths were restored: $failure"
    }
}

function Start-PersonaHidden([string]$Exe, [string]$Arguments, [string]$WorkingDirectory, [string]$HomePath,
    [string]$OutLog, [string]$ErrLog) {
    $info = [Diagnostics.ProcessStartInfo]::new($Exe, $Arguments)
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $info.WindowStyle = [Diagnostics.ProcessWindowStyle]::Hidden
    $info.WorkingDirectory = $WorkingDirectory
    $info.EnvironmentVariables.Remove('JARVIS_HOME')
    $info.EnvironmentVariables['PERSONA_HOME'] = $HomePath
    if ($OutLog -or $ErrLog) {
        if (!$OutLog -or !$ErrLog -or "$Exe$OutLog$ErrLog" -match '["%\r\n]' -or $Arguments -cne 'hub run') {
            throw 'Invalid paths or arguments for the append-log launcher.'
        }
        $quote = { param($value) "'" + $value.Replace("'", "''") + "'" }
        $command = '& {0} hub run 1>>{1} 2>>{2}; exit $LASTEXITCODE' -f (& $quote $Exe),(& $quote $OutLog),(& $quote $ErrLog)
        $info.FileName = 'E:\tools\pwsh-7.7.0\pwsh.exe'
        $info.Arguments = '-NoProfile -EncodedCommand ' + [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($command))
    }
    [Diagnostics.Process]::Start($info)
}

function Get-PersonaHealth($Layout) {
    $base = "http://127.0.0.1:$($Layout.HubPort)"
    Invoke-RestMethod -Uri "$base/api/v1/health" -NoProxy -TimeoutSec 5 -MaximumRedirection 0 -ErrorAction Stop
}

function Test-PersonaBuild($Health, $Build) {
    $Health.ok -is [bool] -and $Health.ok -and $Health.version -ceq $Build.version -and
        [string]$Health.build -ceq [string]$Build.build -and $Health.commit -ceq $Build.commit
}

function Assert-PersonaWeb($Layout) {
    $base = "http://127.0.0.1:$($Layout.HubPort)"
    $index = Invoke-WebRequest -Uri "$base/" -UseBasicParsing -TimeoutSec 5 -MaximumRedirection 0
    if ($index.StatusCode -ne 200 -or [string]@($index.Headers['Content-Type'])[0] -notmatch '^text/html(?:;|$)') {
        throw 'Hub homepage did not return HTTP 200 text/html.'
    }
    $source = [regex]::Match([string]$index.Content, '<script\b[^>]*\bsrc\s*=\s*["''](?:\./|/)?(?<path>assets/[\w./-]+\.js)["'']')
    if (!$source.Success) { throw 'Hub homepage did not reference a JavaScript asset.' }
    $assetPath = '/' + $source.Groups['path'].Value
    $asset = Invoke-WebRequest -Uri "$base$assetPath" -UseBasicParsing -TimeoutSec 5 -MaximumRedirection 0
    if ($asset.StatusCode -ne 200 -or !$asset.RawContentLength -or
        [string]@($asset.Headers['Content-Type'])[0] -notmatch '^(application|text)/(javascript|ecmascript|x-javascript)(?:;|$)') {
        throw "Hub asset $assetPath did not return HTTP 200 with a JavaScript Content-Type."
    }
    Write-Host "Hub homepage and $assetPath returned HTTP 200."
}

function Read-PersonaLinkStatus($Layout, $Link) {
    if (!$Link) { return $false }
    try {
        $status = Get-Content -LiteralPath $Layout.Status -Encoding UTF8 -Raw | ConvertFrom-Json
        return $status.state -ceq 'connected' -and $status.node -ceq 'online' -and [int]$status.pid -eq $Link.Pid
    } catch { return $false }
}

function Start-PersonaServices($Layout, $Build) {
    $null = Assert-PersonaPortOwnership $Layout $null
    $hubLauncher = Start-PersonaHidden $Layout.HubExe 'hub run' $Layout.HubWork $Layout.HubHome $Layout.OutLog $Layout.ErrLog
    try {
        $deadline = [DateTime]::UtcNow.AddSeconds($Layout.ReadySeconds)
        $ready = $false
        do {
            if ($hubLauncher.HasExited) { throw "Hub launcher exited ($($hubLauncher.ExitCode)). Check $($Layout.ErrLog)." }
            $hub = Select-PersonaProcess @(Get-PersonaInventory $Layout) 'hub'
            if ($hub) {
                if ($hub.ParentPid -ne $hubLauncher.Id) { throw 'An unexpected Hub process appeared.' }
                $listeners = @(Assert-PersonaPortOwnership $Layout $hub)
                if ($listeners.LocalPort -contains $Layout.HubPort) {
                    try { $health = Get-PersonaHealth $Layout } catch { $health = $null }
                    if ($health) {
                        if (!(Test-PersonaBuild $health $Build)) { throw 'Hub health reported an unexpected build identity.' }
                        Assert-PersonaWeb $Layout
                        $ready = $true
                        Write-Host "Hub PID $($hub.Pid) healthy at $($Build.version)."
                        break
                    }
                }
            }
            Start-Sleep -Milliseconds 500
        } while ([DateTime]::UtcNow -lt $deadline)
        if (!$ready) { throw 'Hub readiness timed out.' }
    } finally { $hubLauncher.Dispose() }

    $supervisor = Start-PersonaHidden $Layout.SupervisorExe 'supervise' $Layout.NodeHome $Layout.NodeHome
    try {
        $deadline = [DateTime]::UtcNow.AddSeconds($Layout.ReadySeconds)
        do {
            if ($supervisor.HasExited) { throw "Link Supervisor exited ($($supervisor.ExitCode))." }
            $services = Get-PersonaServices @(Get-PersonaInventory $Layout)
            if ($services.Supervisor -and $services.Supervisor.Pid -ne $supervisor.Id) {
                throw 'An unexpected Link Supervisor appeared.'
            }
            if ($services.Hub -and $services.Hub.Pid -eq $hub.Pid -and $services.Node -and
                (Read-PersonaLinkStatus $Layout $services.Link)) {
                if (!(Test-PersonaBuild (Get-PersonaHealth $Layout) $Build)) { throw 'Hub stopped responding with the expected build.' }
                Write-Host "Link PID $($services.Link.Pid) connected, Node PID $($services.Node.Pid) online."
                return
            }
            Start-Sleep -Milliseconds 500
        } while ([DateTime]::UtcNow -lt $deadline)
        throw 'Link and Node readiness timed out.'
    } finally { $supervisor.Dispose() }
}

# Refuse the direct-in-node execution that can terminate its own deployment before readiness/rollback completes.
function Assert-PersonaIndependentCaller($Services) {
    $targets = @($Services.Hub, $Services.Supervisor, $Services.Node, $Services.Link, $Services.Assistant) | Where-Object { $_ }
    $targetPids = @($targets | ForEach-Object Pid)
    $currentId = $PID
    $seen = @{}
    for ($depth = 0; $currentId -gt 0 -and $depth -lt 64; $depth++) {
        if ($targetPids -contains $currentId) { throw 'Run deployment/restore through the independent CIM launcher, outside the Persona service process tree.' }
        if ($seen.ContainsKey($currentId)) { throw 'Cannot verify deployment process ancestry.' }
        $seen[$currentId] = $true
        $proc = Get-CimInstance Win32_Process -Filter "ProcessId=$currentId" -ErrorAction Stop
        if (!$proc) { break }
        $parent = Get-CimInstance Win32_Process -Filter "ProcessId=$($proc.ParentProcessId)" -ErrorAction Stop
        if (!$parent -or $parent.CreationDate -gt $proc.CreationDate) { break }
        $currentId = [int]$parent.ProcessId
    }
}

function Assert-PersonaBuildIdentity($Build) {
    if ($Build.schema -ne 1 -or $Build.version -cnotmatch '^[A-Za-z0-9][A-Za-z0-9._+-]{0,199}$' -or
        $Build.commit -cnotmatch '^[a-fA-F0-9]{40}(?:-dirty)?$' -or [string]$Build.build -cnotmatch '^[0-9]{12}$') {
        throw 'Manifest schema or build identity is invalid.'
    }
}

function New-PersonaBackup($Layout, [string]$Directory) {
    $directoryPath = [IO.Path]::GetFullPath($Directory)
    if (Test-Path -LiteralPath $directoryPath) { throw 'New backup directory already exists; existing backups are never overwritten.' }
    $before = Get-PersonaServices @(Get-PersonaInventory $Layout) -Required
    $health = Get-PersonaHealth $Layout
    $manifest = [ordered]@{
        schema = 1; version = [string]$health.version; commit = [string]$health.commit
        build = [string]$health.build; created_utc = [DateTime]::UtcNow.ToString('o')
    }
    Assert-PersonaBuildIdentity ([pscustomobject]$manifest)
    if (!(Read-PersonaLinkStatus $Layout $before.Link)) { throw 'Link and Node must be online before making a baseline backup.' }
    $records = @(
        @{ Role='hub'; Path=$Layout.HubExe; Name='hub-personad.exe' }
        @{ Role='node'; Path=$Layout.NodeExe; Name='node-personad.exe' }
        @{ Role='link'; Path=$Layout.LinkExe; Name='persona-link.exe' }
        @{ Role='supervisor'; Path=$Layout.SupervisorExe; Name='persona-link-service.exe' }
    )
    foreach ($record in $records) {
        $file = Get-PersonaFile $record.Path
        $manifest[$record.Role] = [ordered]@{
            originalPath=$file.FullName; backupFile=$record.Name; bytes=$file.Length
            sha256=(Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash
        }
    }
    if ($manifest.hub.sha256 -ne $manifest.node.sha256) { throw 'Installed Hub and Node binaries differ; resolve the partial installation before backing up.' }
    $null = New-Item -ItemType Directory -Path $directoryPath -ErrorAction Stop
    foreach ($record in $records) {
        $entry = $manifest[$record.Role]
        $destination = Join-Path $directoryPath $record.Name
        [IO.File]::Copy($record.Path, $destination, $false)
        Assert-PersonaHash $destination $entry.sha256 $entry.bytes
        Assert-PersonaHash $record.Path $entry.sha256 $entry.bytes
    }
    $after = Get-PersonaServices @(Get-PersonaInventory $Layout) -Required
    foreach ($role in @('Hub','Supervisor','Node','Link')) {
        if ($before.$role.Pid -ne $after.$role.Pid -or $before.$role.Created -ne $after.$role.Created) {
            throw 'Services changed during backup; this incomplete backup must not be used.'
        }
    }
    if (!(Test-PersonaBuild (Get-PersonaHealth $Layout) ([pscustomobject]$manifest))) {
        throw 'Baseline health changed during backup; this incomplete backup must not be used.'
    }
    [IO.File]::WriteAllText((Join-Path $directoryPath 'backup-manifest.json'),
        ($manifest | ConvertTo-Json -Depth 8), [Text.UTF8Encoding]::new($false))
    Read-PersonaBackup $Layout $directoryPath
}
