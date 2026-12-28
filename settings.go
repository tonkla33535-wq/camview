package main

import (
	"bytes"; "encoding/base64"; "encoding/csv"; "encoding/json"; "fmt"; "io"; "mime"; "net"; "net/http"; "net/smtp"
	"net/url"; "os"; "path/filepath"; "strconv"; "strings"; "sync/atomic"; "time"
)

type Settings struct {
	KeepDays, CapGB                                                       int
	RecDir                                                                string
	SMTPHost                                                              string
	SMTPPort                                                              int
	SMTPUser, SMTPPass, MailFrom, MailTo, Webhook                         string
	NotifyMin                                                             int
	UpdateOff                                                             bool // ปิดอัปเดตอัตโนมัติ
	HTTPSOnly                                                             bool // เครื่องอื่นต้องใช้ https
	MotionSens                                                            int  // -1 ต่ำ 0 ปกติ 1 สูง
}

// Outage คือช่วงเวลาที่กล้อง (หรือเครื่องบันทึก) ติดต่อไม่ได้
type Outage struct { Cam, Name, From, To string; Notified bool }

var keepDaysV, capGBV atomic.Int64
var recDirV atomic.Value
var httpsOnly atomic.Bool

func recRoot() string {
	if v, _ := recDirV.Load().(string); v != "" { return v }
	return filepath.Join(dir, "rec")
}

// applySettings เรียกขณะถือ mu หรือก่อนเริ่มทำงาน
func applySettings() {
	s := db.Settings
	if s.KeepDays < 1 { s.KeepDays = keepDays }
	if s.CapGB < 1 { s.CapGB = capGB }
	keepDaysV.Store(int64(s.KeepDays)); capGBV.Store(int64(s.CapGB)); recDirV.Store(s.RecDir)
	httpsOnly.Store(s.HTTPSOnly); motionSens.Store(int64(s.MotionSens))
}

func recUsed() (n int64) {
	fs, _ := filepath.Glob(filepath.Join(recRoot(), "*", "*.mp4"))
	for _, f := range fs { if s, err := os.Stat(f); err == nil { n += s.Size() } }
	return
}

func lowDisk() (free, total int64, low bool) {
	free, total = diskFree(recRoot())
	return free, total, free > 0 && (free < 5<<30 || free*20 < total)
}

type setReq struct {
	Action                                        string
	KeepDays, CapGB, SMTPPort, NotifyMin          int
	RecDir, SMTPHost, SMTPUser, SMTPPass          string
	MailFrom, MailTo, Webhook                     string
	On                                            bool
	Sens                                          int
}

func settingsH(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	if u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	if r.Method == "GET" {
		mu.Lock(); s := db.Settings; mu.Unlock()
		if s.KeepDays < 1 { s.KeepDays = keepDays }
		if s.CapGB < 1 { s.CapGB = capGB }
		free, total := diskFree(recRoot())
		reply(w, map[string]any{"KeepDays": s.KeepDays, "CapGB": s.CapGB, "RecDir": s.RecDir, "RecPath": recRoot(), "Used": recUsed(), "Free": free, "Total": total,
			"SMTPHost": s.SMTPHost, "SMTPPort": s.SMTPPort, "SMTPUser": s.SMTPUser, "SMTPPassSet": s.SMTPPass != "", "MailFrom": s.MailFrom, "MailTo": s.MailTo, "Webhook": s.Webhook, "NotifyMin": s.NotifyMin})
		return
	}
	var q setReq
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&q) != nil { http.Error(w, "คำขอไม่ถูกต้อง", 400); return }
	bad := func(m string) { http.Error(w, m, 400) }
	switch q.Action {
	case "saveRec":
		if q.KeepDays < 1 || q.KeepDays > 365 || q.CapGB < 1 || q.CapGB > 100000 { bad("ตั้งค่าไม่ถูกต้อง (วัน 1–365, ขนาด 1–100000 GB)"); return }
		d := strings.TrimSpace(q.RecDir)
		if d != "" {
			if !filepath.IsAbs(d) { bad("ต้องระบุโฟลเดอร์แบบเต็ม เช่น D:\\CameraRec"); return }
			d = filepath.Clean(d)
			t := filepath.Join(d, ".camview-test")
			if os.MkdirAll(d, 0700) != nil || os.WriteFile(t, []byte("x"), 0600) != nil { bad("โฟลเดอร์นี้เขียนไฟล์ไม่ได้"); return }
			os.Remove(t)
		}
		os.MkdirAll(filepath.Join(dir, "rec"), 0700)
		mu.Lock(); db.Settings.KeepDays, db.Settings.CapGB, db.Settings.RecDir = q.KeepDays, q.CapGB, d; applySettings(); save(); mu.Unlock()
		audit(r, u, "settings", fmt.Sprintf("days=%d cap=%dGB dir=%s", q.KeepDays, q.CapGB, d))
	case "saveNotify":
		if q.Webhook != "" { if x, err := url.Parse(q.Webhook); err != nil || (x.Scheme != "http" && x.Scheme != "https") || x.Host == "" { bad("Webhook ต้องขึ้นต้นด้วย http:// หรือ https://"); return } }
		if q.SMTPPort < 0 || q.SMTPPort > 65535 || q.NotifyMin < 0 || q.NotifyMin > 120 { bad("ตั้งค่าไม่ถูกต้อง"); return }
		if q.MailTo != "" { for _, a := range strings.Split(q.MailTo, ",") { if !strings.Contains(a, "@") { bad("อีเมลผู้รับไม่ถูกต้อง"); return } } }
		mu.Lock()
		s := &db.Settings
		s.SMTPHost, s.SMTPPort, s.SMTPUser, s.MailFrom, s.MailTo, s.Webhook, s.NotifyMin = strings.TrimSpace(q.SMTPHost), q.SMTPPort, q.SMTPUser, q.MailFrom, q.MailTo, q.Webhook, q.NotifyMin
		if q.SMTPPass != "" { s.SMTPPass = q.SMTPPass }
		save(); mu.Unlock()
		audit(r, u, "settings", "notify")
	case "test":
		if err := notify("camview: ทดสอบการแจ้งเตือน", "นี่คือข้อความทดสอบจากโปรแกรมดูกล้อง"); err != nil { bad(err.Error()); return }
	case "recAll":
		mu.Lock()
		for i := range db.Cameras { if db.Cameras[i].NVR == "" { db.Cameras[i].Rec = q.On } }
		save(); mu.Unlock()
		audit(r, u, "setRec", fmt.Sprintf("all=%v", q.On))
	case "https", "sens":
		if q.Sens < -1 || q.Sens > 1 { bad("ตั้งค่าไม่ถูกต้อง"); return }
		mu.Lock()
		if q.Action == "https" { db.Settings.HTTPSOnly = q.On } else { db.Settings.MotionSens = q.Sens }
		applySettings(); save(); mu.Unlock()
		audit(r, u, "settings", fmt.Sprintf("%s=%v/%d", q.Action, q.On, q.Sens))
	default:
		bad("คำขอไม่ถูกต้อง"); return
	}
	reply(w, true)
}

// notify ส่งแจ้งเตือนทาง Webhook และอีเมลตามที่ตั้งไว้ (เรียกโดยไม่ถือ mu)
func notify(subject, body string) error {
	mu.Lock(); s := db.Settings; mu.Unlock()
	mailOK := s.SMTPHost != "" && s.MailTo != ""
	if s.Webhook == "" && !mailOK { return fmt.Errorf("ยังไม่ได้ตั้งค่าอีเมลหรือ Webhook") }
	var errs []string
	if s.Webhook != "" {
		b, _ := json.Marshal(map[string]string{"text": subject + "\n" + body})
		resp, err := (&http.Client{Timeout: 8 * time.Second}).Post(s.Webhook, "application/json", bytes.NewReader(b))
		if err != nil { errs = append(errs, "Webhook: "+err.Error()) } else { resp.Body.Close(); if resp.StatusCode >= 300 { errs = append(errs, fmt.Sprintf("Webhook: %d", resp.StatusCode)) } }
	}
	if mailOK {
		port := s.SMTPPort
		if port == 0 { port = 25 }
		from := s.MailFrom
		if from == "" { from = s.SMTPUser }
		to := []string{}
		for _, a := range strings.Split(s.MailTo, ",") { to = append(to, strings.TrimSpace(a)) }
		enc := base64.StdEncoding.EncodeToString([]byte(body))
		var wrapped strings.Builder
		for len(enc) > 76 { wrapped.WriteString(enc[:76] + "\r\n"); enc = enc[76:] }
		wrapped.WriteString(enc)
		msg := "From: " + from + "\r\nTo: " + strings.Join(to, ", ") + "\r\nSubject: " + mime.BEncoding.Encode("UTF-8", subject) + "\r\nDate: " + time.Now().Format(time.RFC1123Z) + "\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + wrapped.String()
		var auth smtp.Auth
		if s.SMTPUser != "" { auth = smtp.PlainAuth("", s.SMTPUser, s.SMTPPass, s.SMTPHost) }
		done := make(chan error, 1)
		go func() { done <- smtp.SendMail(net.JoinHostPort(s.SMTPHost, strconv.Itoa(port)), auth, from, to, []byte(msg)) }()
		select {
		case err := <-done: if err != nil { errs = append(errs, "อีเมล: "+err.Error()) }
		case <-time.After(20 * time.Second): errs = append(errs, "อีเมล: หมดเวลา")
		}
	}
	if len(errs) > 0 { return fmt.Errorf("%s", strings.Join(errs, "; ")) }
	return nil
}

// ---- ประวัติกล้องหลุด (เรียกขณะถือ mu) ----
func outageKey(c Camera) (id, name string) {
	if c.NVR == "" { return c.ID, c.Name }
	for _, x := range db.Recorders { if x.ID == c.NVR { return x.ID, x.Name } }
	return c.NVR, c.Name
}

func openOutage(id, name string) {
	for i := len(db.Outages) - 1; i >= 0; i-- { if db.Outages[i].Cam == id && db.Outages[i].To == "" { return } }
	db.Outages = append(db.Outages, Outage{Cam: id, Name: name, From: time.Now().Format(time.RFC3339)})
	if len(db.Outages) > 500 { db.Outages = db.Outages[len(db.Outages)-500:] }
	save()
}

func closeOutage(id string) {
	for i := len(db.Outages) - 1; i >= 0; i-- {
		o := &db.Outages[i]
		if o.Cam != id || o.To != "" { continue }
		o.To = time.Now().Format(time.RFC3339)
		if o.Notified {
			t, _ := time.Parse(time.RFC3339, o.From)
			go notify("camview: กล้องกลับมาออนไลน์", o.Name+" กลับมาออนไลน์แล้ว (หลุดไป "+time.Since(t).Round(time.Second).String()+")")
		}
		save(); return
	}
}

func notifyDue() {
	mu.Lock()
	min := db.Settings.NotifyMin
	if min < 1 { min = 2 }
	var msgs []string
	for i := range db.Outages {
		o := &db.Outages[i]
		if o.To != "" || o.Notified { continue }
		if t, err := time.Parse(time.RFC3339, o.From); err == nil && time.Since(t) >= time.Duration(min)*time.Minute {
			o.Notified = true
			msgs = append(msgs, o.Name+" ออฟไลน์ตั้งแต่ "+t.Local().Format("15:04 02/01/2006"))
		}
	}
	if len(msgs) > 0 { save() }
	mu.Unlock()
	for _, m := range msgs { go notify("camview: กล้องออฟไลน์", m) }
}

func outagesH(w http.ResponseWriter, r *http.Request) {
	if u := current(r); u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	mu.Lock(); l := make([]Outage, len(db.Outages)); for i, o := range db.Outages { l[len(l)-1-i] = o }; mu.Unlock()
	if r.URL.Query().Get("csv") != "1" { reply(w, l); return }
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="outages.csv"`)
	w.Write([]byte("\xef\xbb\xbf"))
	c := csv.NewWriter(w)
	safe := func(s string) string { if s != "" && strings.ContainsAny(s[:1], "=+-@") { return "'" + s }; return s }
	c.Write([]string{"camera", "from", "to"})
	for _, o := range l { c.Write([]string{safe(o.Name), o.From, o.To}) }
	c.Flush()
}
