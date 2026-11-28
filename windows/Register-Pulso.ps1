param(
    [Parameter(Mandatory)][string]$Executable,
    [Parameter(Mandatory)][string]$Config,
    [switch]$Run
)

$ErrorActionPreference = 'Stop'
$executablePath = (Resolve-Path -LiteralPath $Executable).Path
$configPath = (Resolve-Path -LiteralPath $Config).Path

if ($Run) {
    $logPath = Join-Path (Split-Path -Parent $configPath) 'pulso.log'
    & $executablePath $configPath *>> $logPath
    exit $LASTEXITCODE
}

$user = [Security.Principal.WindowsIdentity]::GetCurrent().Name
$launcher = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
$arguments = '-NoProfile -NonInteractive -ExecutionPolicy RemoteSigned -WindowStyle Hidden -File "{0}" -Executable "{1}" -Config "{2}" -Run' -f $PSCommandPath, $executablePath, $configPath
$action = New-ScheduledTaskAction -Execute $launcher -Argument $arguments -WorkingDirectory (Split-Path -Parent $configPath)
$trigger = New-ScheduledTaskTrigger -AtLogOn -User $user
$principal = New-ScheduledTaskPrincipal -UserId $user -LogonType Interactive -RunLevel Limited
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew
Register-ScheduledTask -TaskName 'Pulso Agent' -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force
