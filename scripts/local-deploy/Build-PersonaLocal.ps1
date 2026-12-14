#Requires -Version 7.0
param(
    [string]$Source,
    [string]$Stage,
    [string]$Version,
    [string]$Commit,
    [switch]$AllowAdditiveMigrations,
    [string]$MigrationProof,
    [switch]$RebuildWeb,
    [ValidateSet('production', 'development-update')][string]$WebMode = 'production',
    [switch]$VerifyOnly,
    [string]$Binary,
    [string]$RuntimeDist
)
$ErrorActionPreference = 'Stop'
$env:PATH = 'E:\tools\persona-local\go1.27.4\go\bin;' + $env:PATH
$env:CGO_ENABLED = '0'
$queue = 'E:\tools\persona-fork-research\heavy-queue.ps1'

function Assert-AntigravityEmbedded([string]$Exe, [string]$Dist) {
    if (!(Test-Path -LiteralPath $Exe -PathType Leaf) -or !(Test-Path -LiteralPath (Join-Path $Dist 'index.json') -PathType Leaf)) {
        throw 'Antigravity verification failed: binary or generated runtime index is missing. Run go generate ./internal/runtimepkg.'
    }
    $checker = @'
import json, mmap, pathlib, sys, tarfile
exe, dist = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])
index = (dist / 'index.json').read_bytes()
parts = json.loads(index).get('persona-antigravity-runtime')
if not isinstance(parts, list) or not parts:
    raise ValueError('Antigravity runtime missing from generated index')
with exe.open('rb') as f, mmap.mmap(f.fileno(), 0, access=mmap.ACCESS_READ) as binary:
    if binary.find(index) < 0:
        raise ValueError('generated runtime index is not embedded in personad')
    companion = False
    for name in parts:
        if pathlib.PurePosixPath(name).name != name or not name.endswith('.tar.gz'):
            raise ValueError('invalid runtime archive name')
        part = dist / name
        content = part.read_bytes()
        if binary.find(content) < 0:
            raise ValueError('runtime archive is not embedded: ' + name)
        with tarfile.open(part, 'r:gz') as archive:
            companion |= any(n.endswith('/companion.mjs') for n in archive.getnames())
    if not companion:
        raise ValueError('Antigravity companion.mjs missing from runtime archives')
print('Antigravity runtime index and all referenced archives are embedded; companion.mjs exists')
'@
    $checker | & python - $Exe $Dist
    if ($LASTEXITCODE -ne 0) { throw 'Antigravity verification failed. Do not deploy this binary.' }
}

if ($VerifyOnly) {
    if (!$Binary -or !$RuntimeDist) { throw 'VerifyOnly requires Binary and RuntimeDist.' }
    Assert-AntigravityEmbedded $Binary $RuntimeDist
    return
}
if (!$Source -or !$Stage -or !$Version -or !$Commit) { throw 'Source, Stage, Version, and Commit are required.' }
$Source = (Get-Item -LiteralPath $Source).FullName
if (Test-Path -LiteralPath $Stage) { throw 'Stage already exists; choose a new output directory.' }
$resolved = (& git -C $Source rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $resolved -cne $Commit) { throw 'Source commit does not match the requested commit.' }
if (& git -C $Source status --porcelain) { throw 'Source worktree is not clean.' }
. "$PSScriptRoot\deployment\DeploymentSafety.ps1"
$sourceBranch = (& git -C $Source branch --show-current).Trim()
if ($LASTEXITCODE -ne 0 -or $sourceBranch -cne 'self-deploy/main') {
    throw '只能从 self-deploy/main 的干净工作区构建，请先把修复合入该分支。'
}
$baseline = Invoke-RestMethod 'http://127.0.0.1:18660/api/v1/health' -NoProxy
if (!$baseline.ok) { throw 'Running Hub is unhealthy.' }
$files = @(Assert-PersonaSourceLine $Source $Commit $baseline.commit -AllowAdditiveMigrations:$AllowAdditiveMigrations)
$proof = $null
if ($files.Count) {
    if (!$MigrationProof) { throw '请用 -MigrationProof 指定隔离库验证记录。' }
    $proof = Get-Content -LiteralPath $MigrationProof -Raw -Encoding utf8 | ConvertFrom-Json -DateKind String
    Assert-PersonaCompatibility $Source $Commit $baseline $proof
}
$liveWeb = 'C:\Users\Administrator\AppData\Local\PersonaLocal\hub\web'
$webHash = (Get-FileHash -LiteralPath "$liveWeb\index.html").Hash
$dist = Join-Path $Source 'server\internal\hub\webdist'
if ((Get-Item -LiteralPath $dist).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Embedded UI directory is a reparse point.' }
$null = New-Item -ItemType Directory -Path $Stage
$Stage = (Get-Item -LiteralPath $Stage).FullName
$readme = [IO.File]::ReadAllBytes((Join-Path $dist 'README.md'))
$webSource = $liveWeb
if ($RebuildWeb) {
    if ($WebMode -eq 'development-update') {
        Write-Warning 'Using the existing Web development updater mode: compilation and resource checks run; performance budgets are not enforced.'
    }
    & python "$Source\scripts\privacy_check.py" *> "$Stage\build-web.log"
    if ($LASTEXITCODE -ne 0) { throw 'Privacy check failed; see build-web.log.' }
    & $script:PersonaPwsh -NoProfile -File $queue "$Source\web" /heavy npm run pake:build *>> "$Stage\build-web.log"
    if ($LASTEXITCODE -ne 0) { throw 'Password client build failed; see build-web.log.' }
    & $script:PersonaPwsh -NoProfile -File $queue "$Source\web" /heavy node node_modules/typescript/bin/tsc -b *>> "$Stage\build-web.log"
    if ($LASTEXITCODE -ne 0) { throw 'Web type check failed; see build-web.log.' }
    & $script:PersonaPwsh -NoProfile -File $queue "$Source\web" /heavy node node_modules/vite/bin/vite.js build --mode $WebMode *>> "$Stage\build-web.log"
    if ($LASTEXITCODE -ne 0) { throw 'Web build failed; see build-web.log.' }
    & $script:PersonaPwsh -NoProfile -File $queue "$Source\web" /heavy node node_modules/vite/bin/vite.js build --config vite.public.config.ts *>> "$Stage\build-web.log"
    if ($LASTEXITCODE -ne 0) { throw 'Public web build failed; see build-web.log.' }
    $webSource = "$Source\web\dist"
}
Remove-Item -LiteralPath $dist -Recurse -Force
$null = New-Item -ItemType Directory -Path $dist
Copy-Item -Path "$webSource\*" -Destination $dist -Recurse -Force
if ($RebuildWeb) { Copy-Item -LiteralPath "$webSource\.build.json" -Destination $dist -Force }
$candidateWebHash = (Get-FileHash -LiteralPath "$dist\index.html").Hash
[IO.File]::WriteAllBytes((Join-Path $dist 'README.md'), $readme)
& pwsh -NoProfile -File $queue "$Source\server" /heavy go run ./internal/webasset/precompress internal/hub/webdist *> "$Stage\build-precompress.log"
if ($LASTEXITCODE -ne 0) { throw 'UI precompression failed; see build-precompress.log.' }
& pwsh -NoProfile -File $queue "$Source\server" go generate ./internal/runtimepkg *> "$Stage\build-runtimepkg.log"
if ($LASTEXITCODE -ne 0) { throw 'Runtime generation failed; see build-runtimepkg.log.' }
$build = [DateTime]::UtcNow.ToString('yyyyMMddHHmm')
$tags = (Get-Content -LiteralPath "$Source\server\build-tags.txt" -Raw).Trim()
$flags = "-s -w -X main.version=$Version -X main.channel=release -X main.build=$build -X main.commit=$Commit"
$exe = Join-Path $Stage 'personad.exe'
& pwsh -NoProfile -File $queue "$Source\server" go build -p 2 -tags $tags -trimpath -buildvcs=false -ldflags $flags -o $exe ./cmd/personad *> "$Stage\build-personad.log"
if ($LASTEXITCODE -ne 0) { throw 'personad build failed; see build-personad.log.' }
Assert-AntigravityEmbedded $exe (Join-Path $Source 'server\internal\runtimepkg\dist')
# Match either resident program without switching the service on the Mac.
$macNodes = [ordered]@{}
$oldOS, $oldArch = $env:GOOS, $env:GOARCH
try {
    $env:GOOS = 'darwin'
    $env:GOARCH = 'arm64'
    foreach ($program in 'personad','persona-node') {
        $name = "$program-darwin-arm64"
        $path = Join-Path $Stage $name
        & $script:PersonaPwsh -NoProfile -File $queue "$Source\server" go build -p 2 -tags $tags -trimpath -buildvcs=false -ldflags $flags -o $path "./cmd/$program" *> "$Stage\build-$name.log"
        if ($LASTEXITCODE -ne 0) { throw "Mac build failed; see build-$name.log." }
        Assert-AntigravityEmbedded $path (Join-Path $Source 'server\internal\runtimepkg\dist')
        Set-Content -LiteralPath "$path.version" -Value $Version -Encoding utf8
        foreach ($file in $name,"$name.version") {
            $item = Get-Item -LiteralPath (Join-Path $Stage $file)
            $macNodes[$file] = @{sha256=(Get-FileHash -LiteralPath $item.FullName).Hash;bytes=$item.Length}
        }
    }
} finally {
    $env:GOOS, $env:GOARCH = $oldOS, $oldArch
}
$after = Invoke-RestMethod 'http://127.0.0.1:18660/api/v1/health' -NoProxy
if ($after.version -cne $baseline.version -or $after.commit -cne $baseline.commit -or [string]$after.build -cne [string]$baseline.build -or (Get-FileHash -LiteralPath "$liveWeb\index.html").Hash -cne $webHash) { throw 'Running release or UI changed during build; do not deploy.' }
$hub = Get-Item -LiteralPath 'E:\tools\persona-local\bin\personad.exe'
$node = Get-Item -LiteralPath 'C:\Users\Administrator\.persona\bin\personad.exe'
[ordered]@{schema=1;version=$Version;channel='release';build=$build;commit=$Commit;mac_nodes=$macNodes;sha256=(Get-FileHash -LiteralPath $exe).Hash;bytes=(Get-Item -LiteralPath $exe).Length;web_index_sha256=$candidateWebHash;baseline=$baseline;baseline_hub_hash=(Get-FileHash -LiteralPath $hub.FullName).Hash;baseline_hub_bytes=$hub.Length;baseline_node_hash=(Get-FileHash -LiteralPath $node.FullName).Hash;baseline_node_bytes=$node.Length;database_migrations=$files;migration_compatibility=$proof;web_rebuilt=[bool]$RebuildWeb;web_mode=$(if ($RebuildWeb) { $WebMode } else { $null });web_reused_from_running_version=$(if ($RebuildWeb) { $null } else { $baseline.version });runtime_dist=(Join-Path $Source 'server\internal\runtimepkg\dist')} | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath "$Stage\manifest.json" -Encoding utf8
& $exe version -v
if ($LASTEXITCODE -ne 0) { throw 'Built personad version check failed.' }
Write-Host "Verified build ready: $Stage"
