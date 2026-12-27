# Windows PowerShell: สร้าง camview.exe ไว้ใน dist\camview-setup
$env:CGO_ENABLED="0"; go vet ./...; if($LASTEXITCODE){exit 1}
New-Item -ItemType Directory -Force dist\camview-setup | Out-Null
go build -ldflags "-s -w -H=windowsgui" -o dist\camview-setup\camview.exe .
Copy-Item bin\go2rtc.exe,installer\install.bat,installer\firewall.bat,installer\reset-admin.bat,installer\camview.ico dist\camview-setup\
Copy-Item installer\README-user.txt dist\camview-setup\README.txt
