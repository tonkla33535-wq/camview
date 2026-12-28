# สถาปัตยกรรม

```
เบราว์เซอร์ (PC/มือถือ)  ──HTTP :8080──►  camview (Go)  ──yaml/restart──►  go2rtc (127.0.0.1:1984 API, :8554 RTSP, :8555 WebRTC)
                                            │  ONVIF/CGI/RTSP-probe                    │ RTSP
                                            └──────────────► กล้อง / DVR / NVR ◄───────┘
```
ภาพจากกล้องแต่ละตัวมีสตรีม `<id>` (รอง) และ `<id>_hd` (หลัก, ถ้าตั้ง HD). `/api/ws?src=<id>` ถูก proxy ไป go2rtc หลังตรวจสิทธิ์.

## ไฟล์ Go
| ไฟล์ | หน้าที่ |
|---|---|
| main.go | `db`, ล็อกอิน/session, `api()` (switch ตาม action), routes, `const version` |
| engine.go | `engineLoop` เจ้าของโปรเซส go2rtc คนเดียว: เปิดใหม่เมื่อหลุด/ค้าง ปรับสตรีมผ่าน API |
| store.go | `DB`, `save()` แบบเขียนไฟล์ชั่วคราวแล้วสลับชื่อ, `loadDB()` กู้จากไฟล์สำรอง |
| update.go | อัปเดตจาก GitHub Releases: ตรวจ SHA-256, ลองรัน, สลับไฟล์, เช็กว่าตอบ, ย้อนกลับ |
| proc_windows.go / proc_other.go | ซ่อนหน้าต่าง go2rtc, ผูกให้ปิดตาม camview (job object), console สำหรับ -reset |
| access.go | `canSee(user, cam)` สิทธิ์รายหมวด/รายกล้อง |
| audit.go | `audit()` เขียน `audit.log`, หน้าประวัติ |
| backup.go / backups.go | นำออก/นำเข้า zip · สำรอง `data.json` รายวัน/กู้คืน |
| camstore.go | ข้อมูลกล้อง: ONVIF info, SD (Dahua CGI + Digest), `sdAll`, `codecOf` |
| storage.go | ค่าคงที่เก็บวิดีโอ (`capGB, keepDays`) + สถิติการใช้พื้นที่ |
| fleet.go | สถานะกล้องทั้งหมด, แผนพื้นที่ 30 วัน, baseline ก่อน/หลังอัปเดต |
| health.go | `/app/health` สาเหตุที่กล้องใช้ไม่ได้ (`State`) · ผลรหัสผิดแคช 10 นาทีแม้กดตรวจใหม่ |
| streams.go | ดึงสตรีม ONVIF, `/app/streams`, สลับ HD |
| ptzx.go | หมุน/ซูม, preset |
| detect.go | `/app/detect` หายี่ห้อ/สตรีม/HD/PTZ จาก IP + รหัส, `camURL()` ตรวจที่อยู่กล้อง |
| probe.go | ทดสอบ RTSP DESCRIBE (Digest/Basic) ก่อนเพิ่มกล้อง |
| recorder.go | DVR/NVR: เพิ่มเครื่องบันทึกแล้วสร้างกล้องรายช่อง |
| nvrplay.go | ย้อนหลังจากเครื่องบันทึก: รายการจาก ISAPI (Hikvision) / mediaFileFind.cgi (Dahua) และสตรีมชั่วคราว `p…` ใน go2rtc ใช้ได้ครั้งเดียว |
| fmp4.go | อ่าน fMP4 จาก go2rtc และเขียน MP4 ปกติ (ไม่แปลงภาพ) |
| motion.go / events.go | การเคลื่อนไหว: ขนาดภาพต่อวินาที + ONVIF PullPoint · `clipDone` ลบเฉพาะคลิปที่แน่ใจว่านิ่ง ผลอยู่ที่ `motion/<id>.txt` |
| clip.go | ตัดคลิป `/app/clip` (งานเบื้องหลัง ไฟล์ใน `clips/` อยู่ 1 ชม.) |
| rehost.go | จำ MAC แล้วหา IP ใหม่ของกล้องที่หาย ลองรหัสครั้งเดียว |
| boot*.go | งาน Task Scheduler เปิดก่อนล็อกอิน (บัญชีผู้ใช้เดิม ไม่ใช่ SYSTEM) |
| tls.go | HTTPS พอร์ตเดียวกับ HTTP, ใบหลัก `ca.pem` จำกัดเฉพาะ IP ภายใน |
| plans.go | แผนผังอาคาร + หมุดกล้องและเครื่องบันทึก (`Pin.Cam` เป็น id ของอย่างใดอย่างหนึ่ง) |
| settings.go | ตั้งค่า (เก็บวิดีโอ, SMTP, Webhook), ประวัติกล้องหลุด, แจ้งเตือน |
| rec.go | งานเบื้องหลัง `every()` (ping, บันทึก, ลบไฟล์เก่า) |
| extra.go / last.go / feedback.go | ภาพแคป · ภาพล่าสุดตอนหลุด · แบบฟอร์มส่งความเห็น |
| disk_unix.go / disk_windows.go | `diskFree` แยกตามระบบ |

## ข้อมูล (data.json ใน `dir`)
`db{Users, Cameras, Feedback, Recorders, Baseline, BaselineAt, Settings, Outages, Plans}`
`Camera{ID,Name,Group,URL,Onvif,User,Pass,Rec,NVR,Ch,CardGB,HD}` · `User{Name,Role,Salt,Hash,Groups,Cams,...}`
`dir` = โฟลเดอร์ของ exe หรือ `$CAMVIEW_DIR`. ไฟล์อื่นใน `dir`: go2rtc(.exe), go2rtc.yaml, audit.log, rec/, plans/, last/, backups/.

## ความปลอดภัย (ต้องรักษาไว้)
- รหัสผ่านผู้ใช้: PBKDF2-SHA256 600k รอบ · บทบาท admin/operator/viewer · ผิด 5 ครั้งต่อ IP ล็อก 5 นาที
- **admin ใช้ได้เฉพาะจากเครื่องที่รันโปรแกรม** (`here()`: loopback + Host เป็น localhost); admin จากเครื่องอื่นถูกลดเป็น operator; session admin หมดอายุเมื่อไม่ใช้งาน 30 นาที
- เครื่องนี้เปิดดู/หมุนได้โดยไม่ล็อกอิน (บทบาท operator) เมื่อมีผู้ใช้แล้ว
- CSRF: endpoint ที่แก้ข้อมูลต้องมี `Content-Type: application/json` (หรือ image/jpeg|png, application/zip สำหรับอัปโหลด)
- ทุก endpoint ภาพ/ควบคุมกล้องต้องผ่าน `canSee`
- URL กล้องจำกัด `rtsp/rtsps/http/https` (go2rtc `exec:` = รันคำสั่งเครื่อง)
- ห้ามส่งรหัสกล้อง/SMTP ไปเบราว์เซอร์ และห้ามลง log/audit/ข้อความผิดพลาด
- กล้องล็อกเมื่อรหัสผิดหลายครั้ง (Imou ~30 ครั้ง): ผลผิดรหัสถูกแคช 10 นาที ห้ามวนลองซ้ำ

## กฎการทำงานพร้อมกัน
`mu` (global) ถูกถือตลอด `switch q.Action` ใน `api()` → **ห้ามทำ I/O เครือข่ายหรือเรียกฟังก์ชันที่ล็อก `mu` ภายใน** (เช่น `camByID`; ใช้ `findCam` ที่ไม่ล็อก). งานที่ต้องเรียกกล้องให้ทำเป็น endpoint แยก (เช่น `/app/probe`, `/app/info`). `startEngine()` เรียกขณะถือ `mu` ได้ (แค่ส่งรายการให้ `engineLoop`). `session()`/`current()` คืนสำเนาผู้ใช้ ห้ามคืนตัวชี้เข้า `db`.

## หน้าเว็บ (web/ ไม่มีขั้นตอน build)
- `core.js` ส่วนกลาง: `T('ไทย','English')`, `api()`, `toast/ask/dialog`, `show()` (ใส่ภาพกล้องลงกรอบ) · `app.js` เมนู เส้นทาง (`#/live`, `#/cam/ID`, `#/play/ID/วัน`, `#/plan`, `#/settings/...`, `#/help`) ล็อกอิน และถามสถานะทุก 10 วินาที
- แต่ละหน้าเป็นฟังก์ชัน `(m, [พารามิเตอร์])` คืน `{leave, refresh(ใหม่,เก่า)}` ได้; `refresh` คืน true = วาดหน้าใหม่ ถ้าไม่คืนจะไม่แตะหน้า (ภาพและฟอร์มที่กำลังพิมพ์ไม่สะดุด)
- `live.js` ดูสด/กล้อง/ย้อนหลัง/แผนผัง · `settings.js` หน้าตั้งค่าทั้งหมด · `space.js` แผนพื้นที่ 30 วัน (ใช้ `perDay` จาก `/app/storage` ถ้าวัดได้ ไม่งั้นใช้อัตราบิตจาก `/app/fleet`) · `qr.js` สร้าง QR code · `video-stream.js`, `video-rtc.js` เสิร์ฟจาก go2rtc (ไม่มีไฟล์ใน repo)

## i18n
ข้อความในหน้าเว็บเขียนคู่กันด้วย `T()`. ข้อความที่ **เซิร์ฟเวอร์** ส่งมาเป็นไทย ต้องเพิ่มคำแปลใน `web/i18n.js` (`EN` ทั้งข้อความ, `SUB` เป็นท่อน) และแสดงผ่าน `msg()`.
