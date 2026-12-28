#!/usr/bin/env bash
# ทดสอบอัปเดตอัตโนมัติจริงกับ Release จำลอง: รุ่นดีต้องติดตั้งได้ รุ่นพังต้องคืนรุ่นเดิม  (ใช้: update-test.sh good|bad|boot)
set -euo pipefail; cd "$(dirname "$0")/.."
MODE=$1; E=""; A=camview-linux-amd64.zip; PY=python3
case "$(uname -s)" in MINGW*|MSYS*) E=.exe; A=camview-setup.zip; PY=python;; esac
T=$(mktemp -d); D=$T/app; mkdir -p "$D" "$T/src" "$T/site"
U=http://127.0.0.1:9999; LD="-X main.updateRepo=o/r -X main.updateAPI=$U -X main.updateWeb=$U"
cp -r ./*.go go.mod web "$T/src"; rm "$T/src/main_test.go"
sed -i 's/^const version = .*/const version = "99.0.0"/' "$T/src/main.go"
[ "$MODE" != bad ] || sed -i 's/^	bg := arg("-background").*/&\n	os.Exit(3)/' "$T/src/main.go"
OLD=$(go run . -version)
go build -ldflags "$LD" -o "$D/camview$E" .; go build -C "$T/src" -ldflags "$LD" -o "$T/new$E" .
cp "bin/go2rtc$E" "$D/"
(cd "$T/site" && $PY - "$T/new$E" "$D/go2rtc$E" "$A" "$E" <<'P'
import sys,os,json,hashlib,zipfile
new,eng,a,e=sys.argv[1:]
r='o/r/releases/download/v99.0.0/';os.makedirs(r);os.makedirs('repos/o/r/releases')
with zipfile.ZipFile(r+a,'w') as z: z.write(new,'x/camview'+e);z.write(eng,'x/go2rtc'+e)
open(r+'SHA256SUMS','w').write(hashlib.sha256(open(r+a,'rb').read()).hexdigest()+'  '+a+'\n')
u='http://127.0.0.1:9999/'+r
json.dump({'tag_name':'v99.0.0','body':'','assets':[{'name':n,'browser_download_url':u+n} for n in (a,'SHA256SUMS')]},open('repos/o/r/releases/latest','w'))
P
)
$PY -m http.server 9999 --bind 127.0.0.1 --directory "$T/site" >/dev/null 2>&1 & S=$!
finish() {
  cat "$D/camview.log" || true; kill $S 2>/dev/null || true
  if [ -n "$E" ]; then taskkill //F //IM camview.exe >/dev/null 2>&1 || true; else pkill -TERM -f "$D/camview" || true; fi
}
trap finish EXIT
if [ "$MODE" = boot ]; then # เปิดผ่านงานของ Windows แบบเดียวกับตอนเปิดเครื่องโดยไม่มีคนล็อกอิน
  "$D/camview$E" "-boot-on=$(powershell -NoProfile -Command '[Security.Principal.WindowsIdentity]::GetCurrent().User.Value' | tr -d '\r')"
  schtasks //Run //TN camview
else "$D/camview$E" -background 2>/dev/null & fi
B=http://localhost:8080; J='Content-Type: application/json'
for i in $(seq 60); do curl -fs $B/app/state >/dev/null && curl -fs -o /dev/null $U/repos/o/r/releases/latest && break; sleep .5; done
curl -fsS -c "$T/c" -H "$J" -d '{"name":"admin","password":"SmokeTest12345"}' $B/app/login
curl -fsS -b "$T/c" -H "$J" -d '{"action":"install"}' $B/app/update; echo
running() { curl -fs $B/app/state 2>/dev/null | sed -n 's/.*"version":"\([^"]*\)".*/\1/p' || true; }
WANT=99.0.0; [ "$MODE" != bad ] || WANT=$OLD
for i in $(seq 120); do
  sleep .5
  [ "$MODE" != bad ] || [ -f "$D/update-failed.txt" ] || continue
  [ "$(running)" = "$WANT" ] && break
done
sleep 2; test "$(running)" = "$WANT"
curl -fsS $B/video-stream.js | grep -q VideoStream   # ตัวส่งภาพกลับมาทำงาน
grep -q '"Name":"admin"' "$D/data.json"              # ข้อมูลเดิมยังอยู่
if [ -n "$E" ] && [ "$MODE" = good ]; then           # ปิด camview แล้ว go2rtc ต้องปิดตาม
  taskkill //F //IM camview.exe >/dev/null; sleep 2
  if tasklist | grep -qi go2rtc; then echo "go2rtc ยังค้าง"; exit 1; fi
fi
if [ "$MODE" = boot ]; then
  curl -fsS -c "$T/c" -H "$J" -d '{"name":"admin","password":"SmokeTest12345"}' $B/app/login # รุ่นใหม่เปิดแล้วต้องล็อกอินใหม่
  curl -fsS -b "$T/c" $B/app/boot | grep -q '"on":true'
  curl -fsS -b "$T/c" -H "$J" -d '{"on":false}' $B/app/boot | grep -q '"on":false'
fi
echo "ผ่าน ($MODE)"
