# Run elevated on the TV after copying GAME-JOTA.exe into the application directory.
[CmdletBinding()]
param([string]$AppDirectory='C:\game-jota', [string]$InteractiveUser='Crist')
$ErrorActionPreference='Stop'
$exe=Join-Path $AppDirectory 'GAME-JOTA.exe'
if (!(Test-Path $exe)) { throw 'GAME-JOTA.exe not found' }
if (!(Test-Path (Join-Path $AppDirectory 'vast_api_key'))) { throw 'Vast key not installed' }
if (!(Test-Path (Join-Path $AppDirectory 'selkies_password'))) { throw 'Selkies password file not installed' }
if (!(Get-Command ssh.exe -ErrorAction SilentlyContinue)) { throw 'OpenSSH Client is required' }
if (!(Test-Path (Join-Path $AppDirectory 'r2.json'))) { throw 'R2 configuration not installed' }
$privateDir=Join-Path $AppDirectory 'private'
New-Item -ItemType Directory -Path $privateDir -Force | Out-Null
& icacls $privateDir /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)(F)' '*S-1-5-32-544:(OI)(CI)(F)' "${InteractiveUser}:(OI)(CI)(M)" | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Could not protect SSH identity directory' }
foreach ($name in @('r2.json', 'vast_api_key', 'selkies_password')) {
    $secretPath=Join-Path $AppDirectory $name
    if (Test-Path $secretPath) {
        & icacls $secretPath /inheritance:r /grant:r '*S-1-5-18:(F)' '*S-1-5-32-544:(F)' "${InteractiveUser}:(M)" | Out-Null
        if ($LASTEXITCODE -ne 0) { throw 'Could not protect launcher credentials' }
    }
}
$desktop=Join-Path "C:\Users\$InteractiveUser" 'Desktop'
$shell=New-Object -ComObject WScript.Shell
$link=$shell.CreateShortcut((Join-Path $desktop 'GAME JOTA.lnk'))
$link.TargetPath=$exe
$link.WorkingDirectory=$AppDirectory
$link.IconLocation=(Join-Path $AppDirectory 'cloud-gaming.ico')+',0'
$link.Description='GAME JOTA - Console na nuvem'
$link.Save()
Remove-Item (Join-Path $desktop 'Jogar na Nuvem.lnk') -Force -ErrorAction SilentlyContinue
$action=New-ScheduledTaskAction -Execute $exe -Argument 'guardian' -WorkingDirectory $AppDirectory
$triggers=@((New-ScheduledTaskTrigger -AtStartup),(New-ScheduledTaskTrigger -Once -At (Get-Date).AddMinutes(1) -RepetitionInterval (New-TimeSpan -Minutes 1)))
$settings=New-ScheduledTaskSettingsSet -StartWhenAvailable -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -MultipleInstances IgnoreNew -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName 'GAME JOTA Guardian' -Action $action -Trigger $triggers -Settings $settings -User 'SYSTEM' -RunLevel Highest -Force | Out-Null
# This on-demand task lets SSH start the GUI in the actual TV user session.
$uiAction=New-ScheduledTaskAction -Execute $exe -WorkingDirectory $AppDirectory
$principal=New-ScheduledTaskPrincipal -UserId $InteractiveUser -LogonType Interactive -RunLevel Limited
$uiSettings=New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew
Register-ScheduledTask -TaskName 'GAME JOTA Console' -Action $uiAction -Principal $principal -Settings $uiSettings -Force | Out-Null
Write-Output 'GAME JOTA installed; shortcut and guardian ready.'
