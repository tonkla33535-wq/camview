#!/usr/bin/env bash
# สร้างตัวติดตั้ง Windows: dist/camview-setup.zip (ต้องมี bin/go2rtc.exe)
set -e; cd "$(dirname "$0")/.."
export CGO_ENABLED=0; go vet ./... ; GOOS=windows go vet ./...
S=dist/camview-setup; rm -rf dist; mkdir -p $S
GOOS=windows GOARCH=amd64 go build -ldflags "-s -w -H=windowsgui" -o $S/camview.exe .
cp bin/go2rtc.exe installer/install.bat installer/firewall.bat installer/reset-admin.bat installer/camview.ico $S/
cp installer/README-user.txt $S/README.txt
(cd dist && zip -qr camview-setup.zip camview-setup)
ls -la dist/camview-setup.zip
