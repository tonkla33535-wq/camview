# Windows PowerShell: สร้างตัวติดตั้งไว้ใน dist\camview-setup  (ตัวอย่าง: scripts\build.ps1 -Repo owner/camview)
param([string]$Repo = "")
$ErrorActionPreference = "Stop"
& "$PSScriptRoot\fetch-go2rtc.ps1"
$env:CGO_ENABLED="0"; go vet ./...; if($LASTEXITCODE){exit 1}
New-Item -ItemType Directory -Force dist\camview-setup | Out-Null
go build -trimpath -ldflags "-s -w -H=windowsgui -X main.updateRepo=$Repo" -o dist\camview-setup\camview.exe .; if($LASTEXITCODE){exit 1}
Copy-Item bin\go2rtc.exe,installer\install.bat,installer\firewall.bat,installer\reset-admin.bat,installer\camview.ico,LICENSE.txt,THIRD-PARTY-NOTICES.txt dist\camview-setup\
Copy-Item installer\README-user.txt dist\camview-setup\README.txt
