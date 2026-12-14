#Requires -Version 7.0
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Stage,
    [string]$Repository = 'E:\tools\persona',
    [switch]$AllowAdditiveMigrations,
    [switch]$PreflightOnly
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot\deployment\PersonaBinaryOnly.Common.ps1"
. "$PSScriptRoot\deployment\DeploymentSafety.ps1"
# Start-PersonaHidden inherits these overrides and sets PERSONA_HOME to HubHome.
$nodeDir = $env:PERSONA_NODE_BINARIES ?? $env:JARVIS_NODE_BINARIES
if (!$nodeDir) { $nodeDir = Join-Path (Get-PersonaLayout).HubHome 'bin\nodes' }
$nodeDir = [IO.Path]::GetFullPath($nodeDir, (Get-PersonaLayout).HubWork)
Invoke-PersonaDeployment -MacNodeDirectory $nodeDir -Stage $Stage -Repository $Repository -Root $PSScriptRoot -PreflightOnly:$PreflightOnly -AllowAdditiveMigrations:$AllowAdditiveMigrations
