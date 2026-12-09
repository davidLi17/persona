# Persona Windows build/test tiers, based on the local heavy-queue.ps1.
# Usage: pwsh -NoProfile -File heavy-queue.ps1 <directory> [/explain] <command...>
# Small named tests run immediately. Heavy commands share one machine mutex.
# No param block: forward Go/npm flags and empty arguments unchanged.
if ($args.Count -lt 2) { Write-Error 'Usage: heavy-queue.ps1 <directory> [/explain] <command...>'; exit 2 }
$WorkDir = [string]$args[0]
$rest = @($args | Select-Object -Skip 1)
$Explain = $rest[0] -eq '/explain'
if ($Explain) { $rest = @($rest | Select-Object -Skip 1) }
$Command = [string[]]$rest
if ($Command.Count -eq 0) { Write-Error 'Missing command'; exit 2 }

function Get-Tier([string[]]$c) {
  $line = ' ' + (($c -join ' ') -replace '\\', '/') + ' '
  $exe = [IO.Path]::GetFileNameWithoutExtension($c[0]).ToLowerInvariant()
  if ($line -match '\s\./\.\.\.\s|\s\.\.\.\s|/\.\.\.\s') { return @('heavy', 'recursive package tree') }
  if ($exe -eq 'go') {
    $offset = 1
    $effectiveDir = $WorkDir
    $goDir = ''
    if ($c.Count -gt 2 -and $c[1] -eq '-C') { $offset = 3; $goDir = $c[2] }
    elseif ($c.Count -gt 1 -and $c[1] -like '-C=*') { $offset = 2; $goDir = $c[1].Substring(3) }
    if ($goDir) { $effectiveDir = if ([IO.Path]::IsPathRooted($goDir)) { $goDir } else { Join-Path $WorkDir $goDir } }
    $sub = if ($c.Count -gt $offset) { $c[$offset] } else { '' }
    if ($sub -in @('build', 'vet', 'install', 'generate')) { return @('heavy', "go $sub") }
    if ($sub -eq 'test') {
      if ($line -notmatch '\s-run(?:=\S+|\s+\S+)') { return @('heavy', 'Go test without a named -run') }
      $packages = @()
      $valueFlags = @('-run', '-bench', '-benchtime', '-timeout', '-count', '-parallel', '-p', '-cpu', '-exec', '-coverpkg', '-coverprofile', '-vet', '-fuzz', '-fuzztime', '-fuzzminimizetime', '-gcflags', '-ldflags', '-tags', '-mod', '-modfile', '-overlay', '-shuffle', '-blockprofile', '-cpuprofile', '-memprofile', '-trace', '-outputdir', '-o')
      for ($i = $offset + 1; $i -lt $c.Count; $i++) {
        $arg = $c[$i]
        if ($arg -eq '-args') { break }
        if ($arg.StartsWith('-')) {
          if ($arg -in $valueFlags) { $i++ }
          continue
        }
        $packages += $arg
      }
      if ($packages.Count -gt 1) { return @('heavy', 'multiple Go packages or files') }
      $package = if ($packages.Count -eq 1) { $packages[0] -replace '\\', '/' } else { '.' }
      $location = (Join-Path $effectiveDir $package) -replace '\\', '/'
      if ($package -match '(^|/)internal/(assistant|node)(/|$)' -or $location -match '(^|/)internal/(assistant|node)(/|$)') {
        return @('heavy', 'large assistant/node package')
      }
      return @('light', 'one ordinary Go package with named tests')
    }
    return @('light', "go $sub")
  }
  if ($exe -in @('tsc', 'vite', 'webpack', 'gradle', 'gradlew')) { return @('heavy', "$exe build/check") }
  if ($exe -in @('npm', 'npx', 'pnpm', 'yarn', 'node')) {
    if ($line -match '\s(build(?::\S+)?|typecheck|lint|tsc|vite\s+build)\s') { return @('heavy', 'frontend build/check') }
    if ($line -match '\s(vitest|jest|test(?::\S+)?)\s') {
      if ($line -match '\.(test|spec)\.[cm]?[jt]sx?\s') { return @('light', 'named frontend test file') }
      return @('heavy', 'frontend tests without a named file')
    }
    return @('light', 'ordinary frontend command')
  }
  return @('light', 'other command')
}

$tier, $why = Get-Tier $Command
[Console]::Error.WriteLine("[persona-build-queue] tier=$tier reason=$why")
if ($Explain) { exit 0 }
$code = 1
if ($tier -eq 'light' -or $env:PERSONA_BUILD_QUEUE_HELD -eq '1') {
  if ($env:PERSONA_BUILD_QUEUE_HELD -eq '1') { [Console]::Error.WriteLine('[persona-build-queue] inherited heavy slot') }
  Push-Location -LiteralPath $WorkDir
  try { & $Command[0] @($Command | Select-Object -Skip 1); $code = $LASTEXITCODE } finally { Pop-Location }
  exit $code
}

try { (Get-Process -Id $PID).PriorityClass = 'BelowNormal' } catch { Write-Error $_; exit 1 }
$env:GOMAXPROCS = [string][Math]::Max(1, [int][Math]::Floor([Environment]::ProcessorCount / 2))
$m = $null
try { $m = [System.Threading.Mutex]::new($false, 'Global\persona-heavy-queue') }
catch { Write-Error "Cannot open machine build queue: $_"; exit 1 }
[Console]::Error.WriteLine('[persona-build-queue] waiting for machine heavy slot')
$start = Get-Date
try { $null = $m.WaitOne() } catch [System.Threading.AbandonedMutexException] { }
try {
  [Console]::Error.WriteLine(("[persona-build-queue] acquired waited_ms={0:N0} priority=BelowNormal GOMAXPROCS={1}" -f ((Get-Date) - $start).TotalMilliseconds, $env:GOMAXPROCS))
  $env:PERSONA_BUILD_QUEUE_HELD = '1'
  Push-Location -LiteralPath $WorkDir
  try { & $Command[0] @($Command | Select-Object -Skip 1); $code = $LASTEXITCODE } finally { Pop-Location }
} finally {
  $m.ReleaseMutex()
  $m.Dispose()
}
exit $code
