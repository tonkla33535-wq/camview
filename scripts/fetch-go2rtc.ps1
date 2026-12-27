# Windows PowerShell: ดาวน์โหลด go2rtc ไว้ใน bin\
$v="v1.9.9"; New-Item -ItemType Directory -Force bin | Out-Null
if(-not (Test-Path bin\go2rtc.exe)){ Invoke-WebRequest "https://github.com/AlexxIT/go2rtc/releases/download/$v/go2rtc_win64.zip" -OutFile $env:TEMP\g.zip; if((Get-FileHash $env:TEMP\g.zip).Hash -ne "3259a04c402cd22b39092119151140d91b7d9898591c8d94422c6f84eddf7380"){ throw 'go2rtc checksum mismatch' }; Expand-Archive $env:TEMP\g.zip bin -Force }
