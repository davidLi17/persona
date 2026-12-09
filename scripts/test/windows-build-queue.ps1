#Requires -Version 7.0
$ErrorActionPreference = 'Stop'
$repo = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$queue = Join-Path $repo 'server/internal/node/buildqueue/heavy-queue.ps1'
$cases = @(
  @{want='light'; cmd=@('go','test','./internal/kb','-run','^TestOne$')},
  @{want='light'; cmd=@('go','test','-run=TestOne','example.org/pkg')},
  @{want='light'; cmd=@('go','test','-run','TestOne','-p','2','.')},
  @{want='heavy'; cmd=@('go','test','./...','-run','TestOne')},
  @{want='heavy'; cmd=@('go','test','./internal/kb')},
  @{want='heavy'; cmd=@('go','test','./one','./two','-run','TestOne')},
  @{want='heavy'; cmd=@('go','test','example.org/one','example.org/two','-run','TestOne')},
  @{want='heavy'; cmd=@('go','test','./internal/node','-run','TestOne')},
  @{want='heavy'; cmd=@('go','test','./internal/assistant','-run','TestOne')},
  @{want='heavy'; cmd=@('go','-C','server','build','./cmd/personad')},
  @{want='heavy'; cmd=@('go','-C','server/internal/node','test','.','-run','TestOne')},
  @{want='light'; cmd=@('go','-C=server','test','./internal/kb','-run','TestOne')},
  @{want='heavy'; cmd=@('go','vet','./one')},
  @{want='heavy'; cmd=@('go','install','./one')},
  @{want='heavy'; cmd=@('go','generate','./one')},
  @{want='light'; cmd=@('npx','vitest','run','src/a.test.tsx')},
  @{want='light'; cmd=@('npm','test','--','src/a.spec.ts')},
  @{want='light'; cmd=@('pnpm','test','src/a.test.ts')},
  @{want='heavy'; cmd=@('pnpm','test')},
  @{want='heavy'; cmd=@('npx','vitest','run')},
  @{want='heavy'; cmd=@('npm','run','build')},
  @{want='heavy'; cmd=@('npm','run','build:production')},
  @{want='heavy'; cmd=@('npx','tsc','--noEmit')},
  @{want='light'; cmd=@('npm','--version')}
)
foreach ($case in $cases) {
  $out = & pwsh -NoProfile -File $queue $repo /explain @($case.cmd) 2>&1
  if ($LASTEXITCODE -or ($out -join "`n") -notmatch "tier=$($case.want) ") { throw "Tier mismatch: $($case.cmd -join ' '): $out" }
  Write-Output "PASS $($case.want): $($case.cmd -join ' ')"
}
Write-Output "PASS $($cases.Count) tier cases"
