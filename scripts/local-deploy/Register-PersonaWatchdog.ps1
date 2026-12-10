#Requires -Version 7.0
[CmdletBinding()]
param([string]$Root=$PSScriptRoot, [string]$TaskName='Persona Hub Health Watchdog')
$ErrorActionPreference='Stop'
$pwsh=(Get-Command pwsh -ErrorAction Stop).Source
$scriptPath=Join-Path $Root 'Persona-HealthWatchdog.ps1'
if (!(Test-Path -LiteralPath $scriptPath -PathType Leaf)) { throw 'Watchdog script missing.' }
$user=[Security.Principal.WindowsIdentity]::GetCurrent().User.Value
$escape={param($s) [Security.SecurityElement]::Escape($s)}
$boundary=[DateTime]::Now.AddMinutes(5).ToString('yyyy-MM-ddTHH:mm:ss')
# S4U runs as the current user without storing a password, including before login.
# No duration on the repeating time trigger means repetition never expires.
$xml=@"
<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>Persona Hub local recovery: 5 minute checks, 10 minute outage threshold, shared deploy lock.</Description></RegistrationInfo>
  <Triggers>
    <BootTrigger><Enabled>true</Enabled><Delay>PT1M</Delay></BootTrigger>
    <TimeTrigger><Repetition><Interval>PT5M</Interval><StopAtDurationEnd>false</StopAtDurationEnd></Repetition><StartBoundary>$boundary</StartBoundary><Enabled>true</Enabled></TimeTrigger>
  </Triggers>
  <Principals><Principal id="Author"><UserId>$user</UserId><LogonType>S4U</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
  <Settings><MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy><DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries><StopIfGoingOnBatteries>false</StopIfGoingOnBatteries><StartWhenAvailable>true</StartWhenAvailable><ExecutionTimeLimit>PT4M</ExecutionTimeLimit><Enabled>true</Enabled><Hidden>true</Hidden></Settings>
  <Actions Context="Author"><Exec><Command>$(& $escape $pwsh)</Command><Arguments>-NoProfile -File &quot;$(& $escape $scriptPath)&quot;</Arguments><WorkingDirectory>$(& $escape $Root)</WorkingDirectory></Exec></Actions>
</Task>
"@
[IO.Directory]::CreateDirectory("$Root\watchdog") | Out-Null
$xml | Set-Content "$Root\watchdog\requested-task.xml" -Encoding utf8
try {
    $null=Register-ScheduledTask -TaskName $TaskName -TaskPath '\' -Xml $xml -Force
    Export-ScheduledTask -TaskName $TaskName | Set-Content "$Root\watchdog\scheduled-task.xml" -Encoding utf8
    @{registered=$true;task_name=$TaskName;at=[DateTimeOffset]::Now.ToString('o')}|ConvertTo-Json|Set-Content "$Root\watchdog\registration-result.json" -Encoding utf8
    Get-ScheduledTask -TaskName $TaskName | Select-Object TaskName,State,@{n='User';e={$_.Principal.UserId}},@{n='LogonType';e={$_.Principal.LogonType}}
} catch [Microsoft.Management.Infrastructure.CimException] {
    if ($_.Exception.Message -notmatch '拒绝访问|Access.*denied') { throw }
    $failure=$_.Exception.Message
    $startup=[Environment]::GetFolderPath('Startup')
    $shortcutPath=Join-Path $startup 'Persona Hub Health Watchdog.lnk'
    $shell=New-Object -ComObject WScript.Shell
    $shortcut=$shell.CreateShortcut($shortcutPath)
    $shortcut.TargetPath=$pwsh; $shortcut.Arguments='-NoProfile -File "'+$scriptPath+'" -Resident'
    $shortcut.WorkingDirectory=$Root; $shortcut.WindowStyle=7; $shortcut.Save()
    $command='"{0}" -NoProfile -File "{1}" -Resident' -f $pwsh,$scriptPath
    $created=Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{
        CommandLine=$command;CurrentDirectory=$Root;
        ProcessStartupInformation=(New-CimInstance Win32_ProcessStartup -ClientOnly -Property @{ShowWindow=[uint16]0;CreateFlags=[uint32]150994944})}
    if ($created.ReturnValue -ne 0) { throw '任务注册与当前用户常驻替代启动均失败。' }
    @{registered=$false;task_name=$TaskName;error=$failure;needs_elevated_task_registration=$true;
        fallback='current-user-startup-resident';shortcut=$shortcutPath;launch_pid=$created.ProcessId;
        interval_seconds=300;at=[DateTimeOffset]::Now.ToString('o')}|ConvertTo-Json|Set-Content "$Root\watchdog\registration-result.json" -Encoding utf8
    Write-Host 'Windows 拒绝注册计划任务；已启用当前用户登录启动的独立看门狗，每 5 分钟检查。开机登录前触发尚未满足。'
}
