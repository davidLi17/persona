#Requires -Version 7.0
[CmdletBinding()]
param(
    [string]$Source = 'E:\tools\persona-extensions',
    [string]$Go = 'E:\tools\persona-local\go1.27.4\go\bin\go.exe'
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$commit = '20e4a2c4722c72fcd033f2825c13206a32275738'
$sourcePath = (Resolve-Path -LiteralPath $Source).Path
if ((& $Go env GOOS) -ne 'windows' -or (& $Go env GOARCH) -ne 'amd64') {
    throw 'Use the Windows amd64 Go toolchain.'
}

# Build only the pinned phone extension and its local Go SDK, in an isolated directory.
$work = (New-Item -ItemType Directory -Path (Join-Path $env:TEMP ("persona-phone-" + [guid]::NewGuid().ToString('N')))).FullName
$archive = Join-Path $work 'source.tar'
git -C $sourcePath archive --format=tar --output="$archive" $commit -- extensions/persona-phone sdk/go
tar.exe -xf $archive -C $work
$src = Join-Path $work 'extensions\persona-phone'
$pkg = Join-Path $work 'persona-phone-0.4.6-windows-amd64'
$null = New-Item -ItemType Directory -Path "$pkg\bin"
$manifest = Get-Content -LiteralPath "$src\persona-extension.json" -Raw -Encoding utf8 | ConvertFrom-Json -AsHashtable
$manifest.runtime.command['windows-amd64'] = 'bin/persona-phone.exe'
$manifest.Remove('tags')
$manifest | ConvertTo-Json -Depth 40 | Set-Content -LiteralPath "$src\persona-extension.json" -Encoding utf8NoBOM
Copy-Item -LiteralPath "$src\persona-extension.json","$src\assets","$src\skills" -Destination $pkg -Recurse
& $Go -C $src build -trimpath -o "$pkg\bin\persona-phone.exe" .
Write-Output $pkg
