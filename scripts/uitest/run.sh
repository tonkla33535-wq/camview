#!/usr/bin/env bash
# ทดสอบหน้าเว็บทั้งโปรแกรมกับกล้องจำลอง (Linux, root, ต้องมี ffmpeg, python3, playwright, go2rtc ใน bin/)
# เครือข่ายแยกจากเครื่องจริง ใช้เวลาประมาณ 1 นาทีครึ่ง ภาพหน้าจออยู่ใน $OUT
set -e; H=$(cd "$(dirname "$0")" && pwd)
if [ -z "$IN" ]; then
 export OUT=${OUT:-$(mktemp -d)} IN=1; mkdir -p "$OUT/cam"; mkdir "$OUT/run" # OUT ต้องเป็นโฟลเดอร์ใหม่ทุกครั้ง
 (cd "$H/../.." && go build -race -ldflags "-X main.updateRepo=o/r -X main.updateAPI=http://127.0.0.1:9999" -o "$OUT/run/camview" . && cp bin/go2rtc "$OUT/run/")
 [ -f "$OUT/cam.mp4" ] || ffmpeg -v error -f lavfi -i testsrc=s=640x360:r=15 -t 20 -c:v libx264 -preset ultrafast -tune zerolatency -g 15 -pix_fmt yuv420p "$OUT/cam.mp4"
 ffmpeg -v error -i "$OUT/cam.mp4" -c copy -movflags +frag_every_frame+empty_moov+default_base_moof "$OUT/frag.mp4" # แบบเดียวกับไฟล์ที่โปรแกรมบันทึก
 echo "ผลอยู่ที่ $OUT"; exec timeout 260 unshare -n -p -f --mount-proc bash "$H/run.sh"
fi
unset HTTPS_PROXY HTTP_PROXY https_proxy http_proxy; set +e; cd "$OUT"; python3 -I "$H/lo.py"
F="exec:ffmpeg -v error -re -stream_loop -1 -i $OUT/cam.mp4 -c copy -rtsp_transport tcp -f rtsp {output}"
echo "{\"log\":{\"rtsp\":\"trace\"},\"api\":{\"listen\":\"127.0.0.1:2984\"},\"rtsp\":{\"listen\":\":554\",\"username\":\"admin\",\"password\":\"Safe1234\"},\"webrtc\":{\"listen\":\"\"},\"streams\":{\"main\":\"$F\",\"sub\":\"$F\",\"stream2\":\"$F\",\"stream1\":\"$F\",\"cam/playback\":\"$F\",\"Streaming/tracks/101\":\"$F\"}}" > cam/c.yaml
run/go2rtc -config cam/c.yaml >cam/log 2>&1 &
python3 -I "$H/cam.py" 2>cam/err &
(cd run && exec ./camview -background 2>race.log) &
for i in $(seq 40); do curl -fs http://localhost:8080/app/state >/dev/null&&break; sleep .2; done
node "$H/ui.js" "$OUT/run"; R=$?
if grep -A12 "DATA RACE\|panic" run/race.log; then R=1; fi; exit $R
