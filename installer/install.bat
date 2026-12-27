@echo off
set "D=%LOCALAPPDATA%\camview"
taskkill /IM camview.exe /F >nul 2>&1
taskkill /IM go2rtc.exe /F >nul 2>&1
ping -n 3 127.0.0.1 >nul
mkdir "%D%" >nul 2>&1
for %%f in (camview.exe go2rtc.exe README.txt reset-admin.bat firewall.bat camview.ico) do copy /Y "%~dp0%%f" "%D%\" >nul || goto fail
for %%f in (LICENSE.txt THIRD-PARTY-NOTICES.txt) do copy /Y "%~dp0%%f" "%D%\" >nul 2>&1
powershell -NoProfile -Command "$s=(New-Object -ComObject WScript.Shell).CreateShortcut([Environment]::GetFolderPath('Desktop')+'\camview.lnk');$s.TargetPath=$env:D+'\camview.exe';$s.WorkingDirectory=$env:D;$s.IconLocation=$env:D+'\camview.ico';$s.WindowStyle=7;$s.Save()"
choice /M "Start camview automatically when Windows starts (it opens in the background)" /C YN /D N /T 20
if not errorlevel 2 powershell -NoProfile -Command "$s=(New-Object -ComObject WScript.Shell).CreateShortcut([Environment]::GetFolderPath('Startup')+'\\camview.lnk');$s.TargetPath=$env:D+'\\camview.exe';$s.Arguments='-background';$s.WorkingDirectory=$env:D;$s.WindowStyle=7;$s.Save()"
powershell -NoProfile -Command "Start-Process -Verb RunAs -Wait -FilePath ($env:D+'\firewall.bat')"
start "" "%D%\camview.exe"
exit /b
:fail
echo Install failed. Extract the whole zip first.
pause
