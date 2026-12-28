# เอกสารส่งต่องาน (สำหรับคน/AI ที่จะทำต่อ)

อ่านตามลำดับ: `README.md` → `docs/ARCHITECTURE.md` → ไฟล์นี้ → `docs/TESTING.md`

## 1) โปรเจกต์นี้คืออะไร
camview = เซิร์ฟเวอร์ Go ตัวเดียว (+ go2rtc) ให้ดูและควบคุมกล้องวงจรปิดหลายยี่ห้อผ่านเบราว์เซอร์ ใช้จริงบนคอม Windows เครื่องเดียว ผู้ใช้หลายคนเข้าผ่านมือถือ/คอมในเครือข่ายเดียวกัน เวอร์ชันปัจจุบัน **2.3.1** (1.0 = รุ่นแรกที่เพิ่มกล้องและหมุนกล้องได้)

## 2) บริบทการใช้งาน
- ภาพมีบุคคลอยู่ในภาพ → ต้องคำนึง PDPA และห้ามทำระบุตัวบุคคลด้วยใบหน้า · HTTPS ปิดเป็นค่าเริ่มต้น ใช้ในเครือข่ายที่เชื่อถือได้เท่านั้น
- กล้องที่ทดสอบจริง: **Imou/Lechange IPC-A22E-B และ A22EP-B**
  - รหัส ONVIF = *Safety Code ใต้กล้อง* (ไม่ใช่รหัสในแอป Imou Life); รหัสดูภาพ (RTSP) เป็นอีกชุด
  - ONVIF พอร์ต 80, RTSP `/cam/realmonitor?channel=1&subtype=1`
  - ไม่ตอบคำสั่งอ่านขนาดการ์ด (Dahua CGI) → ดูในแอป Imou Life
  - รายงาน IP ผิดผ่าน ONVIF → ใช้ IP ที่เชื่อมต่อจริง
- ผู้ใช้ส่วนใหญ่ไม่ใช่ช่างเทคนิค: หน้าจอเรียบง่าย ภาษาไทยเป็นหลัก มีคู่มือภาพ

## 3) สถานะ
ดูรายละเอียดที่ `docs/TESTING.md` — ทดสอบด้วยกล้องจำลองแล้ว, ยืนยันกับ Imou จริงเฉพาะดูภาพ/หมุน/เพิ่มกล้อง, **ฟีเจอร์ 1.8–1.9 ยังไม่ทดสอบกับของจริงและมือถือ**

## 4) ข้อจำกัดที่รู้
- HTTPS ใช้ใบรับรองที่ออกเอง แต่ละเครื่องต้องติดตั้ง `ca.crt` เอง · รหัสกล้อง/SMTP เก็บใน `data.json` เป็นข้อความธรรมดา
- ตัวติดตั้งเป็น `.bat` ไม่ลงชื่อโค้ด (SmartScreen เตือน) · เปิดก่อนล็อกอินใช้ Task Scheduler (S4U) ซึ่งเข้าโฟลเดอร์แชร์ในเครือข่ายไม่ได้
- H.265 เล่นในเบราว์เซอร์ไม่ได้ · ไม่รองรับ USB webcam
- ย้อนหลังจากเครื่องบันทึก: เร่งความเร็วไม่ได้ ตัดคลิปใช้เวลาเท่าความยาวจริง · ใช้พอร์ต 554/80 เท่านั้น · ยังไม่เคยลองกับเครื่องจริง
- พอร์ต 8080 ฝังในโค้ด · เปลี่ยนโฟลเดอร์เก็บวิดีโอไม่ย้ายไฟล์เดิม
- ขนาดต่อวัน/แผน 30 วันเป็นค่าประมาณ
- แจ้งเตือนอีเมลรองรับ SMTP ธรรมดา/STARTTLS (ไม่ใช่ SSL ตรงพอร์ต 465) · LINE Notify ปิดบริการแล้ว ใช้ Webhook

## 5) งานที่ค้าง (เรียงตามที่แนะนำ)
1. ทดสอบกับของจริงตาม TESTING.md แล้วแก้บั๊ก
2. ออกจากระบบเองเมื่อไม่ใช้งาน · ลายน้ำชื่อผู้ใช้บนภาพ · ผู้ใช้เปลี่ยนรหัสเอง · โหมดจอวอลล์ · ดู/ตัดผู้ใช้ออนไลน์
3. สรุปรายสัปดาห์ทางอีเมล
4. **พักไว้ตามคำสั่งผู้ใช้:** สำรองวิดีโอขึ้นคลาวด์/ที่เก็บภายนอก (ต้องผ่านนโยบาย PDPA ก่อน) — ห้ามทำจนกว่าผู้ใช้สั่ง
5. ค้นหาคน/สัตว์/สิ่งของจากภาพ — **เป็นบริการแยก** (อ่านภาพจาก `rtsp://127.0.0.1:8554/<id>` ตรวจด้วย YOLO/ONNX เก็บเหตุการณ์ลง SQLite แล้ว camview มีหน้า "ค้นหา") **ห้ามจำแนกใบหน้า**
6. เพิ่ม Go unit test (`rtspDescribe`, ตัวแยก XML ของ ONVIF)

## 6) กติกาการแก้โค้ด
- Go stdlib เท่านั้น; `go vet ./...` ต้องผ่านทั้ง linux และ `GOOS=windows`
- หน้าเว็บ JS/HTML ล้วน; ข้อความใหม่เขียนด้วย `T('ไทย','English')` ข้อความจากเซิร์ฟเวอร์เพิ่มคำแปลใน `web/i18n.js` แล้วรัน `scripts/uitest/run.sh` (ตรวจข้อความไทยตกค้างให้)
- endpoint ใหม่เกี่ยวกับกล้อง → `canSee`; endpoint แก้ข้อมูล → ตรวจบทบาท + Content-Type; การกระทำสำคัญ → `audit()`
- ห้ามรหัสผ่าน/Safety Code ใน log, audit, ข้อความผิดพลาด, ส่งให้เบราว์เซอร์
- ข้อความผิดพลาดเป็นภาษาคนที่ผู้ใช้ทั่วไปเข้าใจ
- ปล่อยรุ่นใหม่: แก้ `const version` (main.go), `CHANGELOG.md`, `installer/README-user.txt`, กด Run workflow (ดู README)
- ก่อนสร้างไฟล์ใหม่ตรวจชื่อซ้ำ (เคยเขียนทับ `storage.go` มาแล้ว)

## 7) กับดักที่เคยเจอ
- ห้ามทำ I/O เครือข่าย/เรียกฟังก์ชันที่ล็อก `mu` ใน `switch q.Action`
- struct literal แบบเรียงตำแหน่ง (`User{a,b,c}`) พังเมื่อเพิ่มฟิลด์ → ใช้ชื่อฟิลด์
- `video-rtc.js`: ตั้ง `src` ใหม่ขณะต่ออยู่ไม่ reconnect → สลับ HD โดยสร้าง element ใหม่ (เรียก `ondisconnect()` ก่อนแทนที่)
- JS เป็น ES module: ตัวแปรเรียกจาก `page.evaluate` ไม่ได้ → ใช้ `fetch('/app/state')`
- Imou นับรหัสผิด ห้ามวนลองซ้ำ
- `SUB` ใน i18n แทนที่เป็นท่อน ใช้เฉพาะวลียาวเฉพาะตัว
- ห้ามแสดง Safety Code ในภาพหน้าจอที่ส่งให้ผู้อื่น

## 8) ข้อความสำหรับวางให้ AI ตัวอื่น
```
You are continuing development of "camview", a CCTV viewer/controller written in Go (stdlib only) with a vanilla JS web UI (Thai and English), using go2rtc as the video engine and ONVIF for camera control. The project is attached. Read README.md, docs/ARCHITECTURE.md, docs/HANDOFF.md and docs/TESTING.md first.

Rules:
1. Go stdlib only; `go vet ./...` clean; must build for GOOS=windows and linux.
2. Follow the security model in ARCHITECTURE.md: canSee() on every camera endpoint, JSON Content-Type on writes, admin only from localhost, never expose camera/SMTP passwords to the browser or logs, restrict camera URL schemes to rtsp/rtsps/http/https, audit() sensitive actions.
3. Never hold `mu` while doing network I/O or calling functions that lock `mu`.
4. Write UI strings as T('Thai','English'); Thai strings sent by the server need an entry in web/i18n.js. Run scripts/uitest/run.sh.
5. Users are non-technical Thai speakers: plain-language messages, minimal UI.
6. No real cameras are available to you: test with fake servers, and say clearly what you could NOT verify (real cameras, Windows, phones).
7. For each release bump `version` in main.go, update CHANGELOG.md and installer/README-user.txt, build with scripts/build.sh.
8. Cloud backup is paused: do not build it unless asked. Never add face recognition.

My task: <describe the feature or bug; include screenshots/error text and camera brand/model>
```
