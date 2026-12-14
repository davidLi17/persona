#Requires -Version 7.5
$script:PersonaPwsh = 'E:\tools\pwsh-7.7.0\pwsh.exe'
$script:PersonaPg = 'E:\tools\persona-local\postgresql-18.7\pgsql\bin'
$script:PersonaUtf8 = [Text.UTF8Encoding]::new($false, $true)

function Write-PersonaJson([string]$Path, $Value) {
    $pending = "$Path.new-$PID"
    [IO.File]::WriteAllText($pending, ($Value | ConvertTo-Json -Depth 12), $script:PersonaUtf8)
    [IO.File]::Move($pending, $Path, $true)
}

function New-PersonaPrivateDirectory([string]$Path) {
    $null = New-Item -ItemType Directory -Path $Path -ErrorAction Stop
    $sid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
    $acl = [Security.AccessControl.DirectorySecurity]::new()
    $acl.SetAccessRuleProtection($true, $false)
    foreach ($allowed in @($sid, 'S-1-5-18')) {
        $rule = [Security.AccessControl.FileSystemAccessRule]::new(
            [Security.Principal.SecurityIdentifier]::new($allowed), 'FullControl',
            'ContainerInherit,ObjectInherit', 'None', 'Allow')
        $acl.AddAccessRule($rule)
    }
    Set-Acl -LiteralPath $Path -AclObject $acl
}

# All PostgreSQL commands use the same UTF-8 transport, decoder and file writer.
# Passwords exist only in the child environment, never in arguments or logs.
function Invoke-PersonaNative([string]$Exe, [string[]]$Arguments,
        [string]$OutputFile, [string]$ErrorFile, [switch]$Postgres, [switch]$ReadOnly,
        [int]$TimeoutSeconds = 120) {
    $info = [Diagnostics.ProcessStartInfo]::new($Exe)
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $info.WindowStyle = [Diagnostics.ProcessWindowStyle]::Hidden
    $info.RedirectStandardOutput = $true
    $info.RedirectStandardError = $true
    $info.StandardOutputEncoding = $script:PersonaUtf8
    $info.StandardErrorEncoding = $script:PersonaUtf8
    foreach ($argument in $Arguments) { $info.ArgumentList.Add($argument) }
    if ($Postgres) {
        $info.Environment['PGCLIENTENCODING'] = 'UTF8'
        $info.Environment['PGPASSWORD'] = [IO.File]::ReadAllText(
            'C:\Users\Administrator\AppData\Local\PersonaLocal\postgres-init-password.txt').Trim()
        $info.Environment['PGCONNECT_TIMEOUT'] = '10'
        if ($ReadOnly) { $info.Environment['PGOPTIONS'] = '-c default_transaction_read_only=on' }
    }
    $process = [Diagnostics.Process]::Start($info)
    try {
        $stdoutTask = $process.StandardOutput.ReadToEndAsync()
        $stderrTask = $process.StandardError.ReadToEndAsync()
        $timedOut = !$process.WaitForExit($TimeoutSeconds * 1000)
        if ($timedOut) { $process.Kill($true); $process.WaitForExit() }
        $stdout = $stdoutTask.GetAwaiter().GetResult()
        $stderr = $stderrTask.GetAwaiter().GetResult()
        [IO.File]::WriteAllText($OutputFile, $stdout, $script:PersonaUtf8)
        [IO.File]::WriteAllText($ErrorFile, $stderr, $script:PersonaUtf8)
        if ($timedOut) { throw "Command timed out: $([IO.Path]::GetFileName($Exe)); see $ErrorFile" }
        if ($process.ExitCode -ne 0) {
            throw "Command failed ($($process.ExitCode)): $([IO.Path]::GetFileName($Exe)); see $ErrorFile"
        }
    } finally { $process.Dispose(); $info.Environment.Remove('PGPASSWORD') | Out-Null }
}

function Invoke-PersonaPg([string]$Name, [string[]]$Arguments, [string]$Directory,
        [string]$Label, [switch]$ReadOnly) {
    Invoke-PersonaNative -Exe (Join-Path $script:PersonaPg "$Name.exe") -Arguments $Arguments `
        -OutputFile "$Directory\$Label.stdout.txt" -ErrorFile "$Directory\$Label.stderr.txt" `
        -Postgres -ReadOnly:$ReadOnly
}

# A file handle supplies machine-wide exclusion across Windows sessions. Metadata
# is stored in the same file, so another caller can report the owner immediately.
function Get-PersonaDeploymentLock([string]$Path) {
    $owner = $null
    if (Test-Path -LiteralPath $Path) {
        try {
            $reader = [IO.File]::Open($Path, 'Open', 'Read', 'ReadWrite')
            try {
                $sr = [IO.StreamReader]::new($reader, $script:PersonaUtf8)
                try { $owner = $sr.ReadToEnd() | ConvertFrom-Json -DateKind String } finally { $sr.Dispose() }
            } finally { $reader.Dispose() }
        } catch { }
    }
    $held = $false
    try {
        $probe = [IO.File]::Open($Path, 'OpenOrCreate', 'ReadWrite', 'Read')
        $probe.Dispose()
    } catch [IO.IOException] { $held = $true }
    [pscustomobject]@{held=$held; owner=$owner}
}

function Open-PersonaDeploymentLock([string]$Path, [string]$Purpose, [string]$RunDirectory) {
    try { $handle = [IO.File]::Open($Path, 'OpenOrCreate', 'ReadWrite', 'Read') }
    catch [IO.IOException] {
        $status = Get-PersonaDeploymentLock $Path
        throw "部署锁已占用：$($status.owner.user) PID=$($status.owner.pid)，开始于 $($status.owner.started_at)，任务=$($status.owner.purpose)，记录=$($status.owner.run_directory)"
    }
    try {
        $owner = [ordered]@{user=[Security.Principal.WindowsIdentity]::GetCurrent().Name;
            pid=$PID; started_at=[DateTimeOffset]::UtcNow.ToString('o'); purpose=$Purpose;
            run_directory=$RunDirectory; computer=$env:COMPUTERNAME}
        $bytes = $script:PersonaUtf8.GetBytes(($owner | ConvertTo-Json))
        $handle.SetLength(0); $handle.Write($bytes); $handle.Flush($true)
        return $handle
    } catch { $handle.Dispose(); throw }
}

function Get-PersonaAdditions([string]$Repository, [string]$Commit, [string]$LiveCommit) {
    $changes = @(& git -C $Repository diff --no-renames --name-status $LiveCommit $Commit -- server/internal/db/migrations)
    if ($LASTEXITCODE) { throw '无法核对迁移文件。' }
    $tables = @{}
    # Small SQL subset: simple columns, literal IN checks, primary keys and plain indexes on new tables.
    $id = '[a-z_][a-z0-9_]*'
    $names = "$id(?:\s*,\s*$id)*"
    $values = "'[a-z0-9_-]+'(?:\s*,\s*'[a-z0-9_-]+')*"
    $column = "$id\s+(?:text|bigint|integer|boolean|date|timestamptz|uuid|jsonb)(?:\s+NOT\s+NULL)?(?:\s+CHECK\s*\(\s*$id\s+IN\s*\(\s*$values\s*\)\s*\))?"
    $item = "(?:$column|PRIMARY\s+KEY\s*\(\s*$names\s*\))"
    foreach ($change in $changes) {
        if ($change -cnotmatch '^A\t(server/internal/db/migrations/(manager|hub)/[0-9]+_[a-z0-9_]+\.sql)$') {
            throw "仅允许增加迁移文件：$change"
        }
        $file = $Matches[1]
        $part = $Matches[2]
        $sql = (& git -C $Repository show "$Commit`:$file") -join "`n"
        if ($LASTEXITCODE -or !$sql.Trim()) { throw "迁移为空或不可读：$file" }
        foreach ($statement in ($sql.Trim() -replace ';\s*$','') -split ';') {
            if ($statement -match "^\s*CREATE\s+TABLE\s+($id)\s*\(\s*$item(?:\s*,\s*$item)*\s*\)\s*$") {
                $tables["$part/$($Matches[1])"] = $true
            } elseif ($statement -match "^\s*CREATE\s+(?:UNIQUE\s+)?INDEX\s+$id\s+ON\s+($id)\s*\(\s*$names\s*\)\s*$" -and $tables["$part/$($Matches[1])"]) {
                continue
            } else { throw "仅允许新建表及其普通索引：$file" }
        }
        $file
    }
}

function Assert-PersonaCompatibility($Repository, $Commit, $Live, $Proof) {
    if ($Proof.candidate.ok -ne $true -or $Proof.candidate.commit -cnotmatch '^[a-f0-9]{40}$' -or
        $Proof.candidate.table_and_ledger -cne '1|1' -or $Proof.baseline.table_and_ledger -cne '0|0') {
        throw '缺少隔离库迁移验证记录。'
    }
    & git -C $Repository diff --quiet $Proof.candidate.commit $Commit -- server
    if ($LASTEXITCODE) { throw '服务端代码与隔离验证版本不同。' }
    $verified = @($Proof.rollbacks | Where-Object {
        $_.ok -eq $true -and $_.commit -ceq $Live.commit -and $_.version -ceq $Live.version -and
        $_.table_and_ledger -ceq '1|1' -and $_.assistant_connected -eq $true
    })
    if (!$verified.Count) { throw '缺少当前线上版本在迁移后正常启动的验证记录。' }
}

function Assert-PersonaSourceLine([string]$Repository, [string]$Commit, [string]$LiveCommit, [switch]$AllowAdditiveMigrations) {
    foreach ($hash in @($Commit,$LiveCommit)) {
        if ($hash -cnotmatch '^[a-fA-F0-9]{40}$') { throw '提交号缺失或不是完整提交号，拒绝部署。' }
        & git -C $Repository cat-file -e "$hash^{commit}" 2>$null
        if ($LASTEXITCODE -ne 0) { throw "本地仓库缺少提交 $hash，拒绝部署。" }
    }
    & git -C $Repository merge-base --is-ancestor $LiveCommit $Commit
    if ($LASTEXITCODE -ne 0) { throw '会退回线上已有提交：线上提交不是待部署提交的祖先，拒绝部署。' }
    & git -C $Repository merge-base --is-ancestor $Commit refs/heads/self-deploy/main
    if ($LASTEXITCODE -ne 0) { throw '待部署提交不在 self-deploy/main 上，拒绝部署。' }
    $files = @(Get-PersonaAdditions $Repository $Commit $LiveCommit)
    if ($files.Count -and !$AllowAdditiveMigrations) { throw '包含数据库迁移，默认拒绝。' }
    return $files
}

function Assert-PersonaCandidate($Layout, $Candidate, [string]$Stage, [string]$Repository, [switch]$AllowAdditiveMigrations) {
    $live = Get-PersonaHealth $Layout
    if (!$live.ok) { throw '线上健康检查失败，拒绝部署。' }
    $files = @(Assert-PersonaSourceLine $Repository $Candidate.commit $live.commit -AllowAdditiveMigrations:$AllowAdditiveMigrations)
    if (($files -join "`n") -cne ($Candidate.database_migrations -join "`n")) { throw '清单与实际迁移不同。' }
    if ($files.Count) { Assert-PersonaCompatibility $Repository $Candidate.commit $live $Candidate.migration_compatibility }
    if (!(Test-PersonaBuild $live $Candidate.baseline)) { throw '构建时基线与当前线上不同，请重新构建。' }
    Assert-PersonaHash $Layout.HubExe $Candidate.baseline_hub_hash $Candidate.baseline_hub_bytes
    Assert-PersonaHash $Layout.NodeExe $Candidate.baseline_node_hash $Candidate.baseline_node_bytes
    # Check embedded build identity, not only the manifest's claim.
    Invoke-PersonaNative "$Stage\personad.exe" @('version','-v') "$script:PersonaRun\candidate-version.txt" "$script:PersonaRun\candidate-version.err"
    $version = Get-Content "$script:PersonaRun\candidate-version.txt" -Raw -Encoding utf8
    if (!$version.Contains($Candidate.version) -or !$version.Contains([string]$Candidate.build)) {
        throw '程序内的版本与清单不一致，拒绝部署。'
    }
}

# This is the same read-only sequence online and after shutdown. Full settings
# are kept private; no version-specific mutations or hardcoded release SQL.
function Invoke-PersonaSnapshot([string]$Directory) {
    New-PersonaPrivateDirectory $Directory
    foreach ($database in @('postgres','postgres_manager')) {
        Invoke-PersonaPg pg_dump @('-h','127.0.0.1','-p','15432','-U','persona','-d',$database,
            '--no-password','--encoding=UTF8','-Fc','-f',"$Directory\$database.dump") $Directory "$database-dump" -ReadOnly
        Invoke-PersonaPg pg_restore @('--list',"$Directory\$database.dump") $Directory "$database-restore-list" -ReadOnly
    }
    Invoke-PersonaPg psql @('-h','127.0.0.1','-p','15432','-U','persona','-d','postgres_manager',
        '--no-password','-X','-qAt','-v','ON_ERROR_STOP=1','-c',
        "SELECT jsonb_build_object('key',key,'value',value)::text FROM settings ORDER BY key",
        '-o',"$Directory\manager-settings.jsonl") $Directory 'settings-export' -ReadOnly
    $count = 0
    foreach ($line in [IO.File]::ReadLines("$Directory\manager-settings.jsonl", $script:PersonaUtf8)) {
        if ($line.Trim()) { $null = ConvertFrom-Json $line -AsHashtable -Depth 100 -ErrorAction Stop; $count++ }
    }
    Invoke-PersonaPg psql @('-h','127.0.0.1','-p','15432','-U','persona','-d','postgres_manager',
        '--no-password','-X','-qAt','-v','ON_ERROR_STOP=1','-c',
        "SELECT current_setting('client_encoding'), chr(9989), current_setting('transaction_read_only')") $Directory 'encoding-check' -ReadOnly
    if (([IO.File]::ReadAllText("$Directory\encoding-check.stdout.txt",$script:PersonaUtf8)).Trim() -cne ('UTF8|' + [char]9989 + '|on')) {
        throw 'UTF-8 或只读连接验证失败。'
    }
    $files = @(Get-ChildItem -LiteralPath $Directory -File | ForEach-Object {
        @{file=$_.Name;bytes=$_.Length;sha256=(Get-FileHash -LiteralPath $_.FullName).Hash}
    })
    Write-PersonaJson "$Directory\snapshot-verification.json" @{passed=$true;encoding='UTF8';read_only=$true;settings_records=$count;files=$files}
}

function Test-PersonaReady($Layout, $Build) {
    try {
        if (!(Test-PersonaBuild (Get-PersonaHealth $Layout) $Build)) { return $false }
        $services = Get-PersonaServices @(Get-PersonaInventory $Layout) -Required
        return [bool](Read-PersonaLinkStatus $Layout $services.Link)
    } catch { return $false }
}
function Assert-PersonaReady($Layout, $Build) {
    if (!(Test-PersonaReady $Layout $Build)) { throw "Hub/Node/Link 版本或健康验证失败：$($Build.version)" }
}

function New-PersonaRestorePoint($Context, [string]$Directory) {
    $baseline = New-PersonaBackup $Context.Layout $Directory
    if ($baseline.commit -cne $Context.Baseline.commit -or $baseline.version -cne $Context.Baseline.version -or
        [string]$baseline.build -cne [string]$Context.Baseline.build) { throw '恢复点版本发生变化。' }
    $null = Read-PersonaBackup $Context.Layout $Directory
}

function New-PersonaMacSwaps([string]$Stage, $Candidate, [string]$Directory) {
    foreach ($name in 'personad-darwin-arm64','persona-node-darwin-arm64') {
        foreach ($file in $name,"$name.version") {
            $entry = $Candidate.mac_nodes.$file
            if (!$entry) { throw "缺少 Mac 节点构建记录 $file，请用新版构建脚本重新构建。" }
            $source = Join-Path $Stage $file
            Assert-PersonaHash $source $entry.sha256 $entry.bytes
            if ($file -ne $name -and (Get-Content -LiteralPath $source -Raw).Trim() -cne $Candidate.version) {
                throw "Mac 节点版本与 Hub 不一致：$file"
            }
            $target = Join-Path $Directory $file
            $swap = New-PersonaSwap $source $target $entry
            $swap | Add-Member NoteProperty HadOriginal ([IO.File]::Exists($target))
            $swap
        }
    }
}

function Restore-PersonaMacNodes($Context) {
    # The watchdog can recover from the recorded paths even if the controller died mid-swap.
    foreach ($swap in $Context.MacSwaps) {
        if ([IO.File]::Exists($swap.Previous)) {
            [IO.File]::Move($swap.Previous, $swap.Target, $true)
        } elseif (!$swap.HadOriginal -and [IO.File]::Exists($swap.Target)) {
            Assert-PersonaHash $swap.Target $swap.Entry.sha256 $swap.Entry.bytes
            [IO.File]::Delete($swap.Target)
        }
    }
}

function Restore-PersonaBaseline($Context) {
    $baseline = Read-PersonaBackup $Context.Layout $Context.BackupDirectory
    $layout = $Context.Layout
    $changed = $false
    foreach ($role in @('hub','node')) {
        $path = if ($role -eq 'hub') { $layout.HubExe } else { $layout.NodeExe }
        if (!(Test-Path -LiteralPath $path) -or (Get-FileHash -LiteralPath $path).Hash -ne $baseline.$role.sha256) { $changed=$true }
    }
    if (!$changed -and (Test-PersonaReady $layout $baseline)) { return }
    Stop-PersonaServices $layout (Get-PersonaServices @(Get-PersonaInventory $layout))
    if ($changed) {
        $swaps = @(New-PersonaSwap "$($Context.BackupDirectory)\hub-personad.exe" $layout.HubExe $baseline.hub;
            New-PersonaSwap "$($Context.BackupDirectory)\node-personad.exe" $layout.NodeExe $baseline.node)
        Initialize-PersonaSwaps $swaps
        try { Invoke-PersonaSwaps $swaps -AllowMissing } finally { Clear-PersonaPending $swaps }
    }
    Restore-PersonaMacNodes $Context
    Start-PersonaServices $layout $baseline
    Assert-PersonaReady $layout $baseline
    Assert-PersonaHash $layout.HubExe $baseline.hub.sha256 $baseline.hub.bytes
    Assert-PersonaHash $layout.NodeExe $baseline.node.sha256 $baseline.node.bytes
}

function Set-PersonaRecoveryPhase($Context, [string]$Phase) {
    $Context.Phase = $Phase
    Write-PersonaJson $Context.StateFile $Context
}

function Start-PersonaRecoveryWatchdog($Context, [int]$RecoverySeconds=600) {
    $controller = Get-CimInstance Win32_Process -Filter "ProcessId=$PID"
    $Context | Add-Member NoteProperty ControllerPid $PID -Force
    $Context | Add-Member NoteProperty ControllerCreatedTicks $controller.CreationDate.ToUniversalTime().Ticks -Force
    $Context | Add-Member NoteProperty ControllerPath $controller.ExecutablePath -Force
    $Context | Add-Member NoteProperty DeadlineUnixMs ([DateTimeOffset]::UtcNow.AddSeconds($RecoverySeconds).ToUnixTimeMilliseconds()) -Force
    Set-PersonaRecoveryPhase $Context 'armed'
    $command = '"{0}" -NoProfile -File "{1}\Recovery-Watchdog.ps1" -StateFile "{2}"' -f $script:PersonaPwsh,$PSScriptRoot,$Context.StateFile
    try { $created = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{
        CommandLine=$command; CurrentDirectory=$PSScriptRoot;
        ProcessStartupInformation=(New-CimInstance Win32_ProcessStartup -ClientOnly -Property @{ShowWindow=[uint16]0;CreateFlags=[uint32]150994944})}
        if ($created.ReturnValue -ne 0) { throw '独立恢复看门狗启动失败，不能停服。' }
    } catch { Set-PersonaRecoveryPhase $Context 'cancelled'; throw }
    Write-PersonaJson "$($Context.RunDirectory)\watchdog-launch.json" @{pid=$created.ProcessId;deadline_unix_ms=$Context.DeadlineUnixMs}
    $until = [DateTime]::UtcNow.AddSeconds(20)
    do {
        if (Test-Path -LiteralPath "$($Context.RunDirectory)\watchdog-ready.json") { return }
        Start-Sleep -Milliseconds 100
    } while ([DateTime]::UtcNow -lt $until)
    Set-PersonaRecoveryPhase $Context 'cancelled'
    throw '独立恢复看门狗未确认就绪，不能停服。'
}

function Invoke-PersonaStoppedOperation($Context, [scriptblock]$Operation) {
    Start-PersonaRecoveryWatchdog $Context
    try {
        Set-PersonaRecoveryPhase $Context 'stopping'
        Stop-PersonaServices $Context.Layout $Context.Services
        & $Operation
        Assert-PersonaReady $Context.Layout $Context.Candidate
        Set-PersonaRecoveryPhase $Context 'completed'
    } catch {
        $failure = $_
        try {
            Restore-PersonaBaseline $Context
            Assert-PersonaReady $Context.Layout $Context.Baseline
            Set-PersonaRecoveryPhase $Context 'recovered'
            Write-PersonaJson "$($Context.RunDirectory)\failure-recovery.json" @{recovered=$true;commit=$Context.Baseline.commit;error=$failure.Exception.Message}
        } catch {
            Write-PersonaJson "$($Context.RunDirectory)\failure-recovery.json" @{recovered=$false;watchdog_left_armed=$true;
                error=$failure.Exception.Message;recovery_error=$_.Exception.Message}
        }
        throw $failure
    }
}

function Invoke-PersonaDeployment([string]$Stage, [string]$Repository, [string]$Root, [switch]$PreflightOnly, [switch]$AllowAdditiveMigrations, [string]$MacNodeDirectory) {
    $run = Join-Path $Root ('deployment-runs\' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss') + '-' + [guid]::NewGuid().ToString('N').Substring(0,8))
    New-PersonaPrivateDirectory $run
    $script:PersonaRun = $run
    $lock = $null; $swaps = @(); $context = $null
    $result = [ordered]@{status='failed';started_at=[DateTimeOffset]::UtcNow.ToString('o');stage=$Stage;repository=$Repository;
        run_directory=$run;production_stopped=$false;preflight_only=[bool]$PreflightOnly;error=$null}
    Start-Transcript -LiteralPath "$run\deployment.log" | Out-Null
    try {
        $lock = Open-PersonaDeploymentLock "$Root\deployment.lock" 'deploy' $run
        # An unresolved recovery must finish before a fresh deployment can start.
        foreach ($file in Get-ChildItem "$Root\deployment-runs\*\recovery-state.json" -ErrorAction SilentlyContinue) {
            $pending = Get-Content -LiteralPath $file.FullName -Raw -Encoding utf8 | ConvertFrom-Json
            if ($pending.Phase -in @('armed','stopping')) { throw "存在尚未完成的恢复：$($file.FullName)" }
        }
        $Stage = (Get-Item -LiteralPath $Stage).FullName
        $layout = Get-PersonaLayout
        $candidate = Read-PersonaStage $layout "$Stage\personad.exe"
        Assert-PersonaCandidate $layout $candidate $Stage $Repository -AllowAdditiveMigrations:$AllowAdditiveMigrations
        $result['commit']=$candidate.commit
        $result['version']=$candidate.version
        $result['database_migrations']=@($candidate.database_migrations)
        if ($result.database_migrations.Count) { $result['migration_compatibility']=$candidate.migration_compatibility }
        $services = Get-PersonaServices @(Get-PersonaInventory $layout) -Required
        if (!$PreflightOnly) { Assert-PersonaIndependentCaller $services }
        $baseline = $candidate.baseline
        Assert-PersonaReady $layout $baseline
        $macSwaps = @(if ($MacNodeDirectory) { New-PersonaMacSwaps $Stage $candidate $MacNodeDirectory })
        $context = [pscustomobject]@{MacSwaps=$macSwaps;Layout=$layout;Services=$services;Candidate=$candidate;Baseline=$baseline;
            Stage=$Stage;RunDirectory=$run;BackupDirectory="$run\restore-point";StateFile="$run\recovery-state.json";
            LockFile="$Root\deployment.lock";Phase='preparing'}
        Invoke-PersonaSnapshot "$run\online-preflight"
        New-PersonaRestorePoint $context "$run\restore-point"
        # Validate the immutable restore point again after shutdown.
        Assert-PersonaCandidate $layout $candidate $Stage $Repository -AllowAdditiveMigrations:$AllowAdditiveMigrations
        Assert-PersonaReady $layout $baseline
        $swaps = @(New-PersonaSwap "$Stage\personad.exe" $layout.HubExe $candidate;
            New-PersonaSwap "$Stage\personad.exe" $layout.NodeExe $candidate)
        if ($PreflightOnly) { $result.status='preflight-passed'; return }
        if ($macSwaps.Count) {
            [void][IO.Directory]::CreateDirectory($MacNodeDirectory)
            Initialize-PersonaSwaps $macSwaps
        }
        Initialize-PersonaSwaps $swaps
        Invoke-PersonaStoppedOperation $context {
            $result.production_stopped=$true
            Invoke-PersonaSnapshot "$run\stopped-snapshot"
            $null = Read-PersonaBackup $layout "$run\restore-point"
            Invoke-PersonaSwaps $swaps
            if ($macSwaps.Count) { Invoke-PersonaSwaps $macSwaps -AllowMissing }
            Start-PersonaServices $layout $candidate
            Assert-PersonaReady $layout $candidate
            Assert-PersonaHash $layout.HubExe $candidate.sha256 $candidate.bytes
            Assert-PersonaHash $layout.NodeExe $candidate.sha256 $candidate.bytes
            Assert-PersonaWeb $layout
            $null = Invoke-WebRequest "http://127.0.0.1:$($layout.HubPort)/" -NoProxy -OutFile "$run\served-index.html" -TimeoutSec 10
            Assert-PersonaHash "$run\served-index.html" $candidate.web_index_sha256
        }
        $result.status='deployed'; $result['commit']=$candidate.commit
    } catch {
        $result.error=$_.Exception.Message
        if ($context -and $context.Phase -eq 'recovered') { $result.status='failed-recovered' }
        $_ | Out-String | Set-Content "$run\error.txt" -Encoding utf8
        throw
    } finally {
        if ($context -and $context.Phase -in @('stopping','completed','recovered')) { $result.production_stopped=$true }
        $result.finished_at=[DateTimeOffset]::UtcNow.ToString('o')
        Write-PersonaJson "$run\result.json" $result
        try { Clear-PersonaPending ($swaps + @($context.MacSwaps)) } finally { if ($lock) { $lock.Dispose() } }
        Write-Host "结果文件：$run\result.json"
        Write-Host '部署后由主对话执行以下命令，并实际调用本次改动相关的工具：'
        Write-Host 'pwsh -NoProfile -Command ''$PSVersionTable.PSVersion; & "C:\Users\Administrator\.persona\bin\personad.exe" tool --list'''
        Write-Host 'pwsh -NoProfile -Command ''Invoke-RestMethod "http://127.0.0.1:18660/api/v1/health" -NoProxy | Select-Object ok,version,commit,build'''
        Stop-Transcript | Out-Null
    }
}

function Stop-PersonaDeploymentController($Context) {
    $controller = Get-CimInstance Win32_Process -Filter "ProcessId=$($Context.ControllerPid)"
    if (!$controller) { return }
    if ($controller.ExecutablePath -cne $Context.ControllerPath -or
        $controller.CreationDate.ToUniversalTime().Ticks -ne [long]$Context.ControllerCreatedTicks) { return }
    $handle = Get-Process -Id $controller.ProcessId
    try {
        $null=$handle.Handle
        $again=Get-CimInstance Win32_Process -Filter "ProcessId=$($Context.ControllerPid)"
        if ($again -and $again.CreationDate -eq $controller.CreationDate -and $again.ExecutablePath -ceq $controller.ExecutablePath) {
            $handle.Kill($true); $null=$handle.WaitForExit(10000)
        }
    } finally { $handle.Dispose() }
}

function Invoke-PersonaRecoveryWatchdog($Context, [int]$PollMilliseconds=2000) {
    $null = Read-PersonaBackup $Context.Layout $Context.BackupDirectory
    Write-PersonaJson "$($Context.RunDirectory)\watchdog-ready.json" @{pid=$PID;ready=$true}
    while ($true) {
        $Context=Get-Content -LiteralPath $Context.StateFile -Raw -Encoding utf8 | ConvertFrom-Json
        if ($Context.Phase -eq 'cancelled') { return }
        if ($Context.Phase -in @('completed','recovered')) {
            $expected=if ($Context.Phase -eq 'completed') { $Context.Candidate } else { $Context.Baseline }
            if (Test-PersonaReady $Context.Layout $expected) {
                Write-PersonaJson "$($Context.RunDirectory)\watchdog-result.json" @{action='healthy';commit=$expected.commit}; return
            }
        }
        $controller=Get-CimInstance Win32_Process -Filter "ProcessId=$($Context.ControllerPid)"
        $alive=$controller -and $controller.ExecutablePath -ceq $Context.ControllerPath -and
            $controller.CreationDate.ToUniversalTime().Ticks -eq [long]$Context.ControllerCreatedTicks
        if (!$alive -or [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() -ge [long]$Context.DeadlineUnixMs) { break }
        Start-Sleep -Milliseconds $PollMilliseconds
    }
    Stop-PersonaDeploymentController $Context
    while ($true) {
        $lease=$null
        try {
            $lease=Open-PersonaDeploymentLock $Context.LockFile 'recovery' $Context.RunDirectory
            Restore-PersonaBaseline $Context
            Assert-PersonaReady $Context.Layout $Context.Baseline
            Set-PersonaRecoveryPhase $Context 'recovered'
            Write-PersonaJson "$($Context.RunDirectory)\watchdog-result.json" @{action='baseline-recovered';commit=$Context.Baseline.commit}
            return
        } catch {
            Write-PersonaJson "$($Context.RunDirectory)\watchdog-error.json" @{at=[DateTimeOffset]::UtcNow.ToString('o');error=$_.Exception.Message;retrying=$true}
        } finally { if ($lease) { $lease.Dispose() } }
        Start-Sleep -Milliseconds $PollMilliseconds
    }
}

function Invoke-PersonaHealthWatchdog(
    [string]$HealthUrl='http://127.0.0.1:18660/api/v1/health', [string]$StateDirectory,
    [string]$LockFile, [string]$StartScript, [double]$FailureSeconds=600,
    [double]$StaleLockSeconds=1800, [double]$RecoveryCooldownSeconds=600, [string]$DefaultRoot) {
    if (!$StateDirectory) { $StateDirectory="$DefaultRoot\watchdog" }
    if (!$LockFile) { $LockFile="$DefaultRoot\deployment.lock" }
    if (!$StartScript) { $StartScript="$DefaultRoot\Start-Persona.ps1" }
    [IO.Directory]::CreateDirectory($StateDirectory) | Out-Null
    $guard=$null; $lease=$null
    try {
        try { $guard=[IO.File]::Open("$StateDirectory\check.lock",'OpenOrCreate','ReadWrite','None') }
        catch [IO.IOException] { return }
        $stateFile="$StateDirectory\state.json"
        $state=if (Test-Path -LiteralPath $stateFile) { Get-Content $stateFile -Raw -Encoding utf8 | ConvertFrom-Json -DateKind String }
            else { [pscustomobject]@{first_failure=$null;last_start=$null} }
        $healthy=$false
        try { $h=Invoke-RestMethod $HealthUrl -NoProxy -TimeoutSec 5 -MaximumRedirection 0; $healthy=($h.ok -eq $true) } catch { }
        $now=[DateTimeOffset]::UtcNow
        $action='healthy'
        if ($healthy) { $state.first_failure=$null }
        else {
            if (!$state.first_failure) { $state.first_failure=$now.ToString('o') }
            $elapsed=($now-[DateTimeOffset]::Parse($state.first_failure)).TotalSeconds
            $action='waiting-for-10-minutes'
            if ($elapsed -ge $FailureSeconds) {
                $status=Get-PersonaDeploymentLock $LockFile
                $age=if ($status.owner) { ($now-[DateTimeOffset]::Parse($status.owner.started_at)).TotalSeconds } else { 0 }
                if ($status.held -and $age -le $StaleLockSeconds) { $action='deployment-active' }
                elseif ($state.last_start -and ($now-[DateTimeOffset]::Parse($state.last_start)).TotalSeconds -lt $RecoveryCooldownSeconds) { $action='recovery-cooldown' }
                else {
                    # When a live owner exceeds 30 minutes, availability wins. Do
                    # not replace binaries or kill any production process here.
                    if (!$status.held) { $lease=Open-PersonaDeploymentLock $LockFile 'health-watchdog' $StateDirectory }
                    $state.last_start=$now.ToString('o')
                    Write-PersonaJson $stateFile $state
                    Invoke-PersonaNative $script:PersonaPwsh @('-NoProfile','-File',$StartScript) `
                        "$StateDirectory\start-$($now.ToString('yyyyMMddHHmmss')).stdout.txt" `
                        "$StateDirectory\start-$($now.ToString('yyyyMMddHHmmss')).stderr.txt" -TimeoutSeconds 120
                    $action=if ($status.held) { 'started-stale-deployment-lock' } else { 'started' }
                }
            }
        }
        Write-PersonaJson $stateFile $state
        $record=@{at=$now.ToString('o');healthy=$healthy;action=$action;health_url=$HealthUrl;first_failure=$state.first_failure}
        Write-PersonaJson "$StateDirectory\last-result.json" $record
        Add-Content "$StateDirectory\watchdog-$($now.ToString('yyyy-MM-dd')).jsonl" ($record | ConvertTo-Json -Compress) -Encoding utf8
    } catch {
        Write-PersonaJson "$StateDirectory\last-error.json" @{at=[DateTimeOffset]::UtcNow.ToString('o');error=$_.Exception.Message}
        throw
    } finally { if ($lease) { $lease.Dispose() }; if ($guard) { $guard.Dispose() } }
}
