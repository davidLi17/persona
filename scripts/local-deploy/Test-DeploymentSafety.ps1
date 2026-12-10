#Requires -Version 7.0
param([string]$Root=$PSScriptRoot, [string]$Evidence='E:\tools\persona-local\deployment-evidence')
$ErrorActionPreference='Stop'
. "$Root\deployment\PersonaBinaryOnly.Common.ps1"
. "$Root\deployment\DeploymentSafety.ps1"
$sandbox=Join-Path ([IO.Path]::GetTempPath()) ('persona-deployment-test-'+[guid]::NewGuid().ToString('N'))
[IO.Directory]::CreateDirectory($sandbox) | Out-Null
[IO.Directory]::CreateDirectory($Evidence) | Out-Null
$cases=[Collections.Generic.List[object]]::new()
function Assert($Condition,[string]$Message) { if (!$Condition) { throw $Message } }
function Case([string]$Name,[scriptblock]$Body) {
    & $Body
    $cases.Add(@{name=$Name;passed=$true})
    Write-Host "PASS $Name"
}
function Invoke-TestGit([string[]]$Arguments) {
    $output=& git -C $script:repo @Arguments 2>&1
    if ($LASTEXITCODE -ne 0) { throw ($output -join "`n") }
    return $output
}
$script:repo="$sandbox\repo"
[IO.Directory]::CreateDirectory($repo)|Out-Null
$null=Invoke-TestGit @('init','-b','self-deploy/main')
$null=Invoke-TestGit @('config','user.name','Deployment Test')
$null=Invoke-TestGit @('config','user.email','test@localhost')
'base'|Set-Content "$repo\a.txt"
$null=Invoke-TestGit @('add','.'); $null=Invoke-TestGit @('commit','-qm','baseline')
$script:old=(Invoke-TestGit @('rev-parse','HEAD')).Trim()
'new'|Set-Content "$repo\a.txt"
$null=Invoke-TestGit @('commit','-qam','candidate')
$script:new=(Invoke-TestGit @('rev-parse','HEAD')).Trim()
$null=Invoke-TestGit @('checkout','-qb','fix/old-branch',$old)
'side'|Set-Content "$repo\side.txt"
$null=Invoke-TestGit @('add','.'); $null=Invoke-TestGit @('commit','-qm','side')
$script:side=(Invoke-TestGit @('rev-parse','HEAD')).Trim()
$null=Invoke-TestGit @('checkout','self-deploy/main')

Case 'old-branch-refused-with-regression-message' {
    $message=''
    try { Assert-PersonaSourceLine $repo $side $new } catch { $message=$_.Exception.Message }
    Assert ($message -like '*会退回线上已有提交*') $message
}
Case 'commit-outside-self-deploy-main-refused' {
    $message=''
    try { Assert-PersonaSourceLine $repo $side $old } catch { $message=$_.Exception.Message }
    Assert ($message -like '*不在 self-deploy/main*') $message
}
Case 'valid-forward-line-accepted' { Assert-PersonaSourceLine $repo $new $old }
Case 'builder-rejects-old-branch-before-build-or-http' {
    $null=Invoke-TestGit @('checkout','fix/old-branch')
    $message=''
    try { & "$Root\Build-PersonaLocal.ps1" -Source $repo -Stage "$sandbox\never-built" -Version 'test' -Commit $side }
    catch { $message=$_.Exception.Message }
    finally { $null=Invoke-TestGit @('checkout','self-deploy/main') }
    Assert ($message -like '*只能从 self-deploy/main*') "Wrong build rejection: $message"
    Assert (!(Test-Path "$sandbox\never-built")) 'Rejected build created output.'
}

Case 'concurrent-second-process-refused-with-owner-and-time' {
    $path="$sandbox\concurrent.lock"
    $handle=Open-PersonaDeploymentLock $path 'test-holder' $sandbox
    try {
        $owner=(Get-PersonaDeploymentLock $path).owner
        $helper="$sandbox\lock-client.ps1"
        @'
param($Library,$LockFile,$Output)
. $Library
try { $lease=Open-PersonaDeploymentLock $LockFile 'second' 'second'; $lease.Dispose(); 'UNEXPECTED'|Set-Content $Output; exit 1 }
catch { $_.Exception.Message|Set-Content $Output -Encoding utf8; exit 0 }
'@ | Set-Content $helper -Encoding utf8
        Invoke-PersonaNative $script:PersonaPwsh @('-NoProfile','-File',$helper,"$Root\deployment\DeploymentSafety.ps1",$path,"$sandbox\second-message.txt") "$sandbox\second.out" "$sandbox\second.err"
        $message=Get-Content "$sandbox\second-message.txt" -Raw
        Assert ($message.Contains($owner.user) -and $message.Contains([string]$owner.pid) -and $message.Contains($owner.started_at)) 'Owner metadata was not reported.'
    } finally { $handle.Dispose() }
    $again=Open-PersonaDeploymentLock $path 'released-test' $sandbox; $again.Dispose()
}

# Exercise the real controller, backup validation, hash-checked binary swaps and
# restoration. Only Windows service, HTTP and PostgreSQL I/O are substituted.
$script:readBackupOriginal=${function:Read-PersonaBackup}
$script:restorePointOriginal=${function:New-PersonaRestorePoint}
foreach ($failure in @('online-backup','online-settings','online-restore-point','stop-partial','stopped-backup','stopped-settings','restore-point-validation','swap-hub','swap-node','start','health','web','success')) {
    Case "controller-$failure" {
        $caseRoot=Join-Path $sandbox $failure
        [IO.Directory]::CreateDirectory("$caseRoot\stage")|Out-Null
        foreach ($name in @('hub.exe','node.exe','link.exe','supervisor.exe')) { 'old-bytes'|Set-Content "$caseRoot\$name" }
        'candidate-bytes'|Set-Content "$caseRoot\stage\personad.exe"
        $script:probe=@{failure=$failure;stops=0;starts=0;ready=$true;watchdog=$false;armed=$false;snapshots=0;root=$caseRoot}
        $script:layout=[pscustomobject]@{HubExe="$caseRoot\hub.exe";NodeExe="$caseRoot\node.exe";
            LinkExe="$caseRoot\link.exe";SupervisorExe="$caseRoot\supervisor.exe";HubPort=1}
        $script:baseline=[pscustomobject]@{schema=1;version='old';build='202612100001';commit=$old}
        $hub=Get-Item $layout.HubExe; $exe=Get-Item "$caseRoot\stage\personad.exe"
        $script:candidate=[pscustomobject]@{schema=1;version='new';channel='release';build='202612100002';commit=$new;
            sha256=(Get-FileHash $exe.FullName).Hash;bytes=$exe.Length;baseline=$baseline;
            baseline_hub_hash=(Get-FileHash $hub.FullName).Hash;baseline_hub_bytes=$hub.Length;
            baseline_node_hash=(Get-FileHash $hub.FullName).Hash;baseline_node_bytes=$hub.Length;database_migrations=@();web_index_sha256='unused'}
        Write-PersonaJson "$caseRoot\stage\manifest.json" $candidate
        $script:current=$baseline
        function Get-PersonaLayout { $script:layout }
        function Get-PersonaHealth {
            if (!$script:probe.ready) { throw 'fake unavailable' }
            [pscustomobject]@{ok=$true;version=$script:current.version;commit=$script:current.commit;build=$script:current.build}
        }
        function Get-PersonaInventory { @() }
        function Get-PersonaServices {
            [pscustomobject]@{Hub=@{Pid=101;Created='same'};Supervisor=@{Pid=102;Created='same'};Node=@{Pid=103;Created='same'};Link=@{Pid=104;Created='same'}}
        }
        function Read-PersonaLinkStatus { $script:probe.ready }
        function Assert-PersonaIndependentCaller { }
        function Invoke-PersonaNative($Exe,$Arguments,$OutputFile,$ErrorFile) {
            [IO.File]::WriteAllText($OutputFile,"new channel release build 202612100002")
            [IO.File]::WriteAllText($ErrorFile,'')
        }
        function Invoke-PersonaSnapshot([string]$Directory) {
            $script:probe.snapshots++
            $phase=if ($script:probe.snapshots -eq 1) { 'online' } else { 'stopped' }
            if ($script:probe.failure -eq "$phase-backup") { throw 'injected pg_dump failure' }
            New-PersonaPrivateDirectory $Directory
            'backup'|Set-Content "$Directory\dump"
            if ($script:probe.failure -eq "$phase-settings") { throw 'injected settings export failure' }
            '{"key":"test","value":"✅"}'|Set-Content "$Directory\manager-settings.jsonl" -Encoding utf8
        }
        function New-PersonaRestorePoint($Context,$Directory) {
            if ($script:probe.failure -eq 'online-restore-point') { throw 'injected restore preparation failure' }
            & $script:restorePointOriginal $Context $Directory
        }
        function Start-PersonaRecoveryWatchdog($Context) { $script:probe.watchdog=$true; $script:probe.armed=$true; Set-PersonaRecoveryPhase $Context 'armed' }
        function Stop-PersonaServices {
            Assert $script:probe.watchdog 'Stop happened before watchdog readiness.'
            $script:probe.stops++; $script:probe.ready=$false
            if ($script:probe.stops -eq 1 -and $script:probe.failure -eq 'stop-partial') { throw 'injected partial stop' }
        }
        function Read-PersonaBackup($Layout,$Directory) {
            if ($script:probe.stops -eq 1 -and $script:probe.failure -eq 'restore-point-validation' -and !$script:probe.validation_failed) {
                $script:probe.validation_failed=$true; throw 'injected transient restore-point validation failure'
            }
            & $script:readBackupOriginal $Layout $Directory
        }
        function Invoke-PersonaSwaps($Swaps,[switch]$AllowMissing) {
            # Actual file moves and hashes; inject a failure after one or two copies.
            foreach ($swap in $Swaps) {
                [IO.File]::Move($swap.Pending,$swap.Target,$true)
                Assert-PersonaHash $swap.Target $swap.Entry.sha256 $swap.Entry.bytes
                if (!$AllowMissing -and (($script:probe.failure -eq 'swap-hub' -and $swap.Target -eq $script:layout.HubExe) -or
                    ($script:probe.failure -eq 'swap-node' -and $swap.Target -eq $script:layout.NodeExe))) { throw 'injected file swap failure' }
            }
        }
        function Start-PersonaServices($Layout,$Build) {
            $script:probe.starts++
            if ($Build.version -eq 'new' -and $script:probe.failure -eq 'start') { throw 'injected start failure' }
            $script:current=$Build; $script:probe.ready=$true
            if ($Build.version -eq 'new' -and $script:probe.failure -eq 'health') { $script:probe.ready=$false }
        }
        function Assert-PersonaWeb {
            if ($script:probe.failure -eq 'web') { throw 'injected web check failure' }
        }
        function Invoke-WebRequest { param($Uri,[switch]$NoProxy,$OutFile,$TimeoutSec) 'web'|Set-Content $OutFile }
        # Skip the fake web's hash only; binaries and restore files use real hashes.
        $candidate.web_index_sha256=(Get-FileHash -InputStream ([IO.MemoryStream]::new([Text.Encoding]::UTF8.GetBytes("web$([Environment]::NewLine)")))).Hash
        Write-PersonaJson "$caseRoot\stage\manifest.json" $candidate
        $caught=''
        try { Invoke-PersonaDeployment "$caseRoot\stage" $repo $caseRoot } catch { $caught=$_.Exception.Message }
        $run=(Get-ChildItem "$caseRoot\deployment-runs" -Directory).FullName
        $result=Get-Content "$run\result.json" -Raw | ConvertFrom-Json
        if ($failure -like 'online-*') {
            Assert ($probe.stops -eq 0 -and $result.status -eq 'failed') 'Preflight failure stopped services.'
            Assert ($caught -like '*injected*') "Wrong preflight failure: $caught"
        } elseif ($failure -eq 'success') {
            Assert ($result.status -eq 'deployed' -and !$caught) "Success failed: $caught"
        } else {
            Assert ($result.status -eq 'failed-recovered' -and $probe.ready) "Not recovered ($failure): $caught"
            Assert ((Get-Content $layout.HubExe -Raw).Trim() -eq 'old-bytes') 'Hub binary not restored.'
            Assert ((Get-Content $layout.NodeExe -Raw).Trim() -eq 'old-bytes') 'Node binary not restored.'
        }
    }
}

Case 'snapshot-valid-empty-json-key-and-invalid-json-rejection' {
    . "$Root\deployment\DeploymentSafety.ps1"
    $script:invalidJson=$false
    function Invoke-PersonaPg($Name,[string[]]$Arguments,$Directory,$Label,[switch]$ReadOnly) {
        Assert ([bool]$ReadOnly) 'Snapshot connection was not read-only.'
        if ($Name -eq 'pg_dump') { 'archive'|Set-Content $Arguments[($Arguments.IndexOf('-f')+1)] }
        if ($Name -eq 'psql' -and $Arguments.Contains('-o')) {
            $text=if ($script:invalidJson) { '{invalid' } else { '{"key":"example","value":{"":"✅"}}' }
            $text|Set-Content $Arguments[($Arguments.IndexOf('-o')+1)] -Encoding utf8
        }
        if ($Label -eq 'encoding-check') { ('UTF8|'+[char]9989+'|on')|Set-Content "$Directory\encoding-check.stdout.txt" -Encoding utf8 }
    }
    Invoke-PersonaSnapshot "$sandbox\json-valid"
    Assert (Test-Path "$sandbox\json-valid\snapshot-verification.json") 'Valid JSON rejected.'
    $script:invalidJson=$true; $caught=''
    try { Invoke-PersonaSnapshot "$sandbox\json-invalid" } catch { $caught=$_.Exception.Message }
    Assert ([bool]$caught) 'Invalid JSON was accepted.'
    Assert (!(Test-Path "$sandbox\json-invalid\snapshot-verification.json")) 'Invalid JSON got a passed record.'
}

# Real swap implementation, without the per-case injected replacement.
. "$Root\deployment\PersonaBinaryOnly.Common.ps1"
. "$Root\deployment\DeploymentSafety.ps1"
Case 'real-swap-undoes-partial-file-replacement' {
    $dir="$sandbox\real-swap"; [IO.Directory]::CreateDirectory($dir)|Out-Null
    'old'|Set-Content "$dir\target"; 'new'|Set-Content "$dir\source"
    $entry=@{sha256=(Get-FileHash "$dir\source").Hash;bytes=(Get-Item "$dir\source").Length}
    $swaps=@(New-PersonaSwap "$dir\source" "$dir\target" $entry; New-PersonaSwap "$dir\source" "$dir\missing-target" $entry)
    Initialize-PersonaSwaps $swaps
    try { Invoke-PersonaSwaps $swaps } catch { }
    Assert ((Get-Content "$dir\target" -Raw).Trim() -eq 'old') 'Partial swap did not undo.'
}

Case 'health-watchdog-fake-url-threshold-start-and-fresh-lock-suppression' {
    $dir="$sandbox\health"; [IO.Directory]::CreateDirectory($dir)|Out-Null
    $start="$dir\fake-start.ps1"
    "Add-Content -LiteralPath '$dir\starts.txt' -Value 'start'"|Set-Content $start
    $params=@{HealthUrl='http://127.0.0.1:1/not-a-production-health-url';StateDirectory=$dir;LockFile="$dir\deploy.lock";
        StartScript=$start;FailureSeconds=0.3;StaleLockSeconds=1800;RecoveryCooldownSeconds=0.2}
    Invoke-PersonaHealthWatchdog @params
    Assert (!(Test-Path "$dir\starts.txt")) 'First failure started services too early.'
    Start-Sleep -Milliseconds 400
    $held=Open-PersonaDeploymentLock "$dir\deploy.lock" 'fresh-deployment' $dir
    try { Invoke-PersonaHealthWatchdog @params; Assert (!(Test-Path "$dir\starts.txt")) 'Fresh deployment lock ignored.' }
    finally { $held.Dispose() }
    Invoke-PersonaHealthWatchdog @params
    Assert ((Get-Content "$dir\starts.txt").Count -eq 1) 'Threshold did not execute exactly one fake startup.'
    Assert ((Get-Content "$dir\last-result.json" -Raw|ConvertFrom-Json).action -eq 'started') 'Startup result missing.'
    # Test the explicitly required exception for a lock older than 30 minutes.
    $stale=[IO.File]::Open("$dir\deploy.lock",'Open','ReadWrite','Read')
    try {
        $metadata=@{user='test';pid=$PID;started_at=[DateTimeOffset]::UtcNow.AddMinutes(-31).ToString('o');purpose='stale-test'}|ConvertTo-Json
        $bytes=[Text.Encoding]::UTF8.GetBytes($metadata); $stale.SetLength(0); $stale.Write($bytes); $stale.Flush($true)
        Start-Sleep -Milliseconds 300
        Invoke-PersonaHealthWatchdog @params
        Assert ((Get-Content "$dir\starts.txt").Count -eq 2) 'Stale lock blocked recovery.'
        Assert ((Get-Content "$dir\last-result.json" -Raw|ConvertFrom-Json).action -eq 'started-stale-deployment-lock') 'Stale-lock result missing.'
    } finally { $stale.Dispose() }
}

Case 'independent-cim-watchdog-ready-before-stop-survives-controller-and-recovers' {
    $dir="$sandbox\independent"; [IO.Directory]::CreateDirectory($dir)|Out-Null
    Copy-Item "$Root\deployment\Recovery-Watchdog.ps1" $dir
    Copy-Item "$Root\deployment\PersonaBinaryOnly.Common.ps1" $dir
    Copy-Item "$Root\deployment\DeploymentSafety.ps1" $dir
    # Only this private copy changes service adapters. The real independent
    # launch, readiness, timeout, PID identity, shared lock and loop are exercised.
    @'
function Read-PersonaBackup { @{} }
function Restore-PersonaBaseline($Context) { Write-PersonaJson "$($Context.RunDirectory)\fake-restored.json" @{restored=$true;pid=$PID} }
function Assert-PersonaReady { }
function Test-PersonaReady { $false }
'@ | Add-Content "$dir\DeploymentSafety.ps1" -Encoding utf8
    @'
param($Directory)
. "$Directory\PersonaBinaryOnly.Common.ps1"
. "$Directory\DeploymentSafety.ps1"
$ctx=[pscustomobject]@{RunDirectory=$Directory;BackupDirectory=$Directory;StateFile="$Directory\state.json";
LockFile="$Directory\deploy.lock";Phase='preparing';Baseline=@{version='old';commit='old'};Layout=@{}}
$lease=Open-PersonaDeploymentLock $ctx.LockFile 'hung-test-controller' $Directory
Start-PersonaRecoveryWatchdog $ctx -RecoverySeconds 2
'stop-permitted-only-after-ready'|Set-Content "$Directory\stop-marker.txt"
Start-Sleep -Seconds 30
'@ | Set-Content "$dir\controller.ps1" -Encoding utf8
    $controller=Start-Process -FilePath $script:PersonaPwsh -ArgumentList @('-NoProfile','-File',"$dir\controller.ps1",$dir) -WindowStyle Hidden -PassThru
    try {
        $until=[DateTime]::UtcNow.AddSeconds(20)
        while (!(Test-Path "$dir\watchdog-result.json") -and [DateTime]::UtcNow -lt $until) { Start-Sleep -Milliseconds 100 }
        Assert (Test-Path "$dir\watchdog-ready.json") 'No independent acknowledgement.'
        Assert (Test-Path "$dir\stop-marker.txt") 'Controller never received readiness.'
        Assert $controller.WaitForExit(3000) 'Hung controller was not stopped.'
        Assert (Test-Path "$dir\fake-restored.json") 'Independent recovery did not run.'
        Assert ((Get-Content "$dir\watchdog-result.json" -Raw|ConvertFrom-Json).action -eq 'baseline-recovered') 'Recovery result missing.'
    } finally { if (!$controller.HasExited) { $controller.Kill($true) }; $controller.Dispose() }
}

$scriptFiles=@('Build-PersonaLocal.ps1','Deploy-Persona.ps1','Persona-HealthWatchdog.ps1','Register-PersonaWatchdog.ps1',
    'Test-DeploymentSafety.ps1','deployment\PersonaBinaryOnly.Common.ps1','deployment\DeploymentSafety.ps1','deployment\Recovery-Watchdog.ps1')
$hashes=@($scriptFiles | ForEach-Object { @{file=$_;sha256=(Get-FileHash (Join-Path $Root $_)).Hash} })
Write-PersonaJson "$Evidence\isolated-tests.json" @{passed=$true;at=[DateTimeOffset]::Now.ToString('o');sandbox=$sandbox;cases=@($cases);script_hashes=$hashes}
Write-Host "$($cases.Count) cases passed; evidence: $Evidence\isolated-tests.json"
