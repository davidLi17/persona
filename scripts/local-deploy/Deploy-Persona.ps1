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
Invoke-PersonaDeployment -Stage $Stage -Repository $Repository -Root $PSScriptRoot -PreflightOnly:$PreflightOnly -AllowAdditiveMigrations:$AllowAdditiveMigrations
