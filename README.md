# camview — โปรแกรมดูและควบคุมกล้องวงจรปิดผ่านเว็บ (v2.1.0)

โปรแกรมเดียวรันบน Windows/Linux เปิดจากเบราว์เซอร์ทั้งคอมและมือถือ ดูหลายกล้องพร้อมกัน หลายยี่ห้อ เพิ่มกล้องด้วย IP หมุน/ซูม (ONVIF) บันทึกและดูย้อนหลัง แจ้งกล้องหลุด จัดสิทธิ์ผู้ใช้ ภาษาไทย/อังกฤษ

## ภาษาและเทคโนโลยี
| ส่วน | ใช้อะไร |
|---|---|
| เซิร์ฟเวอร์ | **Go 1.25+** (ไลบรารีมาตรฐานเท่านั้น ไม่มี dependency) ไฟล์ exe ตัวเดียว ฝังหน้าเว็บด้วย `go:embed` |
| หน้าเว็บ | **JavaScript / HTML / CSS ล้วน** (ไม่มีขั้นตอน build) — `app.js` (โครงหน้า/ล็อกอิน), `live.js` (ดูสด/กล้อง/ย้อนหลัง/แผนผัง), `settings.js`, `space.js` (แผนพื้นที่), `help.js`, `core.js` (ส่วนกลาง), `i18n.js` (แปลข้อความจากเซิร์ฟเวอร์), PWA (`manifest.json`) |
| ตัวส่งภาพ | **go2rtc v1.9.9** (โปรแกรมภายนอก) — RTSP → WebRTC/MSE; camview เฝ้าและเปิดใหม่เองเมื่อหยุด เพิ่ม/ลบกล้องผ่าน API โดยไม่รีสตาร์ท |
| ควบคุมกล้อง | ONVIF (SOAP + WS-Security), Dahua CGI (อ่าน SD), RTSP DESCRIBE (ทดสอบการเชื่อมต่อ) |
| ตัวติดตั้ง | `.bat` + PowerShell (สร้างทางลัด, Firewall, เปิดอัตโนมัติ) |
| ทดสอบ | Python (เซิร์ฟเวอร์กล้องจำลอง) + Playwright — ดู `docs/TESTING.md` |

## เริ่มพัฒนาใน VS Code
1. ติดตั้ง [Go](https://go.dev/dl/) 1.25+ และส่วนเสริม **Go** (VS Code จะแนะนำเอง)
2. ได้ `go2rtc` มาไว้ใน `run/`: มี `bin/go2rtc.exe` ให้แล้ว (Windows) หรือรัน `bash scripts/fetch-go2rtc.sh` (ต้องออกอินเทอร์เน็ตได้) / `scripts/fetch-go2rtc.ps1`
3. กด **F5** (Run: "camview (dev)") — ข้อมูลทดสอบไปอยู่ใน `run/` ผ่านตัวแปร `CAMVIEW_DIR` ไม่ปนกับข้อมูลจริง
4. เปิด http://localhost:8080 (เครื่องนี้ดูได้โดยไม่ล็อกอิน; สร้างผู้ดูแลครั้งแรกที่หน้านั้น)
5. ตรวจโค้ด: Task **vet** · สร้างตัวติดตั้ง Windows: Task **build installer** (`bash scripts/build.sh` → `dist/camview-setup.zip`)

แก้หน้าเว็บ (`web/*`) ต้องรีสตาร์ทโปรแกรมเพราะฝังใน exe

## ปล่อยรุ่นใหม่ (เครื่องที่ติดตั้งไว้จะอัปเดตเอง)
1. แก้ `const version` ใน `main.go` และเพิ่มหัวข้อรุ่นนั้นใน `CHANGELOG.md` แล้ว push
2. เปิดหน้า [ปล่อยรุ่นใหม่](https://github.com/tonkla33535-wq/camview/actions/workflows/release.yml) กด **Run workflow** (หรือ push tag ที่ตรงกับเลขเวอร์ชัน เช่น `v1.10.1`)
3. GitHub Actions จะทดสอบ สร้างไฟล์ และเผยแพร่ Release ให้ เครื่องที่ติดตั้งไว้ตรวจทุก 6 ชั่วโมง

ข้อกำหนด: repo ต้องเป็น **public** (โปรแกรมดาวน์โหลดโดยไม่ใช้รหัส) · ใครที่แก้ repo นี้ได้ = ส่งโปรแกรมไปรันบนทุกเครื่องได้ ให้เปิดยืนยันตัวตนสองชั้น (2FA) ของบัญชี GitHub

## สัญญาอนุญาต
ดู `LICENSE.txt` และ `THIRD-PARTY-NOTICES.txt` (go2rtc เป็น MIT)

## โครงสร้าง
```
*.go            ไฟล์ Go แยกตามหน้าที่ (main.go = เส้นทาง/ล็อกอิน/ตั้งค่าเริ่มต้น)
web/            หน้าเว็บทั้งหมด
installer/      ไฟล์ติดตั้ง Windows + README-user.txt (คู่มือผู้ใช้)
bin/            go2rtc ที่ใช้รวมในตัวติดตั้ง (ไม่ขึ้น git)
scripts/        fetch-go2rtc / build (.sh และ .ps1)
docs/           ARCHITECTURE.md  HANDOFF.md  TESTING.md
CHANGELOG.md    ประวัติเวอร์ชัน
```

## เอกสารที่ควรอ่านต่อ
- `docs/HANDOFF.md` — **อ่านก่อนทำต่อ** สถานะ ข้อจำกัด งานค้าง กฎ และข้อความสำหรับวางให้ AI ตัวอื่น
- `docs/ARCHITECTURE.md` — โครงสร้างข้อมูล ความปลอดภัย การล็อก API
- `docs/TESTING.md` — ทดสอบอะไรไปแล้ว / ยังไม่ได้ทดสอบ

## หมายเหตุสำคัญ
- `data.json` และ `go2rtc.yaml` มีรหัสผ่านกล้อง **ห้ามส่งหรือ commit**
- ห้ามเปิดพอร์ต 8080 ออกอินเทอร์เน็ต (ยังไม่มี HTTPS)
