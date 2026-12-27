#!/usr/bin/env bash
# สร้างไฟล์สำหรับ Release: ตัวติดตั้ง Windows, ชุด Linux และ SHA256SUMS ไว้ใน dist/
# UPDATE_REPO=เจ้าของ/ชื่อ repo ที่โปรแกรมจะไปหารุ่นใหม่ (เว้นว่าง = ปิดระบบอัปเดต)
set -euo pipefail; cd "$(dirname "$0")/.."
bash scripts/fetch-go2rtc.sh
export CGO_ENABLED=0; go vet ./...; GOOS=windows go vet ./...
R="${UPDATE_REPO:-}"; L="-s -w -X main.updateRepo=$R"
[ -n "$R" ] || echo "คำเตือน: ไม่ได้ตั้ง UPDATE_REPO โปรแกรมชุดนี้จะไม่อัปเดตเอง"
W=dist/camview-setup; X=dist/camview-linux-amd64; rm -rf dist; mkdir -p $W $X
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$L -H=windowsgui" -o $W/camview.exe . &
P=$!; GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$L" -o $X/camview .; wait $P
cp bin/go2rtc.exe installer/*.bat installer/camview.ico $W/; cp bin/go2rtc $X/
for d in $W $X; do cp installer/README-user.txt $d/README.txt; cp LICENSE.txt THIRD-PARTY-NOTICES.txt $d/; done
cd dist; zip -qr camview-setup.zip camview-setup; zip -qr camview-linux-amd64.zip camview-linux-amd64
sha256sum camview-setup.zip camview-linux-amd64.zip > SHA256SUMS; cat SHA256SUMS
