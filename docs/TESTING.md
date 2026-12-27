# การทดสอบ

## ทดสอบแล้ว (Linux, เซิร์ฟเวอร์กล้องจำลอง + Playwright, ก่อนรุ่น 1.9)
API และสิทธิ์ทุกตัว · บันทึก/ลบไฟล์เก่า · ประวัติกล้องหลุดและแจ้ง Webhook/SMTP · preset/HD/แผนผัง · สำรอง/กู้คืน/นำออก/นำเข้า · audit · ทดสอบเชื่อมต่อ RTSP (Digest) · i18n ทุกหน้า · build และ `go vet` ทั้ง linux และ windows

## รุ่น 1.10.0
- `go test -race ./...` (กู้ data.json, สิทธิ์, ล็อกอิน, ลบไฟล์เก่า, กล้องหลุด, ตรวจไฟล์อัปเดต) · `scripts/smoke.sh` เปิดโปรแกรมจริง (รันใน CI ทั้ง Linux และ Windows)
- กล้องจำลอง (go2rtc+ffmpeg) + Playwright: ภาพสด บันทึก ฆ่า go2rtc แล้วกลับมาเอง เพิ่มกล้องโดยภาพอื่นไม่สะดุด ทุกหน้าในโหมดอังกฤษ
- อัปเดตจากเซิร์ฟเวอร์ Release จำลอง: สำเร็จ และรุ่นใหม่พังแล้วคืนรุ่นเดิม (Linux) · ทั้งสองกรณีรันบน Windows จริงใน CI ด้วย (`scripts/update-test.sh`) · `-reset` ผ่าน Wine
- **ยังไม่ได้ทดสอบ:** กล้องจริง, ตัวติดตั้ง .bat และแอนตี้ไวรัสบน Windows, PTZ จริง, มือถือ

## ยืนยันกับของจริง
Imou IPC-A22E-B / A22EP-B บน Windows: ดูภาพ, หมุนกล้อง (ใช้ Safety Code), เพิ่ม/แก้ไข/ลบกล้อง.

## ยังไม่เคยทดสอบกับของจริง
- ตัวติดตั้งครบทุกขั้น (Firewall, เปิดอัตโนมัติ, ทางลัด) บนเครื่องอื่น/SmartScreen
- DVR/NVR Hikvision/Dahua, ยี่ห้ออื่น (Hikvision, Tapo, Reolink ฯลฯ)
- PTZ preset, HD, แผนผัง, ตั้งค่าเก็บวิดีโอ, อีเมล/Webhook จริง, ดูย้อนหลังนานๆ
- มือถือ iOS/Android (PWA, ดูผ่าน Wi-Fi)
- อ่านขนาดการ์ดจริง (Imou รุ่นข้างต้นไม่ตอบคำสั่งนี้)

## เครื่องมือทดสอบ
ชุดสคริปต์ Python (เซิร์ฟเวอร์จำลอง) **ไม่ได้รวมในแพ็กเกจนี้** (ไฟล์ชั่วคราวหายไปก่อนส่งออก) ถ้าต้องทดสอบ ให้เขียนเซิร์ฟเวอร์จำลองใหม่:
- ONVIF SOAP (GetCapabilities/GetProfiles/GetStreamUri/ContinuousMove/GetSystemDateAndTime) ที่พอร์ตใดก็ได้
- Dahua CGI + HTTP Digest (`/cgi-bin/storageDevice.cgi?action=getDeviceAllInfo`, user admin)
- RTSP ที่ตอบ DESCRIBE แบบ Digest; แหล่งภาพ go2rtc ทดสอบด้วย ffmpeg `testsrc` → `rtsp://127.0.0.1:8600/t`
- รับ Webhook (HTTP POST) และ SMTP ธรรมดา เพื่อทดสอบแจ้งเตือน
- Playwright (Chromium) เปิด http://localhost:8080 แล้วเดินทุกหน้า เช็ก console error และ scan ข้อความไทยตกค้างในโหมดอังกฤษ
โปรดจำไว้ว่า `page.evaluate` เรียกตัวแปรในโมดูลไม่ได้ ให้ใช้ `fetch('/app/state')`.
