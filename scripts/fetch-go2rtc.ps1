# Windows PowerShell: ดาวน์โหลด go2rtc ไว้ใน bin\
$v="v1.9.9"; New-Item -ItemType Directory -Force bin | Out-Null
if(-not (Test-Path bin\go2rtc.exe)){ Invoke-WebRequest "https://github.com/AlexxIT/go2rtc/releases/download/$v/go2rtc_win64.zip" -OutFile $env:TEMP\g.zip; Expand-Archive $env:TEMP\g.zip bin -Force }
