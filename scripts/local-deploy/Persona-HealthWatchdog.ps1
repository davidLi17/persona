#Requires -Version 7.0
[CmdletBinding()]
param(
    [string]$HealthUrl = 'http://127.0.0.1:18660/api/v1/health',
    [string]$StateDirectory = "$PSScriptRoot\watchdog",
    [string]$LockFile = "$PSScriptRoot\deployment.lock",
    [string]$StartScript = "$PSScriptRoot\Start-Persona.ps1",
    [double]$FailureSeconds = 600,
    [double]$StaleLockSeconds = 1800,
    [double]$RecoveryCooldownSeconds = 600,
    [switch]$Resident
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\deployment\DeploymentSafety.ps1"
$parameters=@{}
foreach ($key in $PSBoundParameters.Keys) { if ($key -ne 'Resident') { $parameters[$key]=$PSBoundParameters[$key] } }
if (!$Resident) { Invoke-PersonaHealthWatchdog @parameters -DefaultRoot $PSScriptRoot; return }
# Current-user Startup fallback for a non-elevated caller unable to register tasks.
# The same health check runs every five minutes; the resident lock prevents twins.
[IO.Directory]::CreateDirectory($StateDirectory)|Out-Null
try { $residentLock=[IO.File]::Open("$StateDirectory\resident.lock",'OpenOrCreate','ReadWrite','None') }
catch [IO.IOException] { return }
try {
    Write-PersonaJson "$StateDirectory\resident.json" @{pid=$PID;started_at=[DateTimeOffset]::UtcNow.ToString('o');interval_seconds=300}
    while ($true) {
        try { Invoke-PersonaHealthWatchdog @parameters -DefaultRoot $PSScriptRoot } catch { }
        Start-Sleep -Seconds 300
    }
} finally { $residentLock.Dispose() }
