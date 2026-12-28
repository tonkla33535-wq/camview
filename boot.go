package main

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// เปิดพร้อม Windows โดยไม่ต้องล็อกอิน: งานใน Task Scheduler ที่ทำงานด้วยบัญชีเดิมของผู้ใช้ (ไม่ใช่ SYSTEM)
// เพราะโปรแกรมอยู่ในโฟลเดอร์ที่ผู้ใช้เขียนได้ ถ้ารันเป็น SYSTEM ใครแก้ไฟล์ได้ก็คุมทั้งเครื่องได้

const bootTask = "camview"

var sidRx = regexp.MustCompile(`^S-1-[0-9-]{5,180}$`)

func bootXML(sid, exe string) string {
	esc := func(s string) string { var b strings.Builder; xml.EscapeText(&b, []byte(s)); return b.String() }
	return `<?xml version="1.0"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
<RegistrationInfo><Description>camview starts with Windows</Description><SecurityDescriptor>D:(A;;FA;;;BA)(A;;FA;;;SY)(A;;FA;;;` + sid + `)</SecurityDescriptor></RegistrationInfo>
<Triggers><BootTrigger><Enabled>true</Enabled><Delay>PT20S</Delay></BootTrigger></Triggers>
<Principals><Principal id="Author"><UserId>` + sid + `</UserId><LogonType>S4U</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
<Settings><MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy><DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries><StopIfGoingOnBatteries>false</StopIfGoingOnBatteries><AllowHardTerminate>false</AllowHardTerminate><StartWhenAvailable>true</StartWhenAvailable><ExecutionTimeLimit>PT0S</ExecutionTimeLimit><Priority>5</Priority></Settings>
<Actions Context="Author"><Exec><Command>` + esc(exe) + `</Command><Arguments>-background -boot</Arguments><WorkingDirectory>` + esc(filepath.Dir(exe)) + `</WorkingDirectory></Exec></Actions>
</Task>`
}

func bootH(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	if u == nil || u.Role != "admin" {
		http.Error(w, "เฉพาะผู้ดูแล", 403)
		return
	}
	if r.Method != "GET" {
		var q setReq
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&q) != nil {
			http.Error(w, "คำขอไม่ถูกต้อง", 400)
			return
		}
		if runtime.GOOS != "windows" {
			http.Error(w, "ใช้ได้เฉพาะบน Windows", 400)
			return
		}
		if err := setBoot(q.On); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		audit(r, u, "settings", map[bool]string{true: "boot=on", false: "boot=off"}[q.On])
	}
	reply(w, map[string]any{"ok": runtime.GOOS == "windows", "on": bootOn(), "https": httpsOnly.Load(), "print": caPrint(), "ips": lanIPs()})
}
