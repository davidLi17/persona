#Requires -Version 7.0
param([Parameter(Mandatory)][string]$StateFile)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\PersonaBinaryOnly.Common.ps1"
. "$PSScriptRoot\DeploymentSafety.ps1"
$context = Get-Content -LiteralPath $StateFile -Raw -Encoding utf8 | ConvertFrom-Json
Invoke-PersonaRecoveryWatchdog $context
