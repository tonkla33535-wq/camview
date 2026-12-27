#!/usr/bin/env bash
# เปิดโปรแกรมจริงในโฟลเดอร์ชั่วคราว ตรวจหน้าเว็บ ตัวส่งภาพ และการสร้างบัญชี แล้วปิด
set -euo pipefail; cd "$(dirname "$0")/.."
E=""; case "$(uname -s)" in MINGW*|MSYS*) E=.exe;; esac
D=$(mktemp -d); go build -o "$D/camview$E" .; cp "bin/go2rtc$E" "$D/"
"$D/camview$E" -background & P=$!
trap 'cat "$D/camview.log" || true; kill $P 2>/dev/null || true' EXIT
B=http://localhost:8080
for i in $(seq 60); do curl -fs $B/app/state >/dev/null && break; sleep .5; done
curl -fsS $B/app/state; curl -fsS $B/ | grep -q '<title>'
curl -fsS $B/video-stream.js | grep -q VideoStream
J='Content-Type: application/json'
curl -fsS -c "$D/c" -H "$J" -d '{"name":"admin","password":"SmokeTest12345"}' $B/app/login
curl -fsS -b "$D/c" $B/app/state | grep -q '"role":"admin"'
test -s "$D/data.json"
echo "ผ่าน"
