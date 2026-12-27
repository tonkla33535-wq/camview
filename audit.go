package main

import (
	"encoding/csv"; "net"; "net/http"; "os"; "path/filepath"; "strings"; "sync"; "time"; "fmt"
)

var (
	auditMu   sync.Mutex
	auditSeen = map[string]time.Time{}
)

// audit บันทึกประวัติการใช้งานลง audit.log (ไม่บันทึกรหัสผ่าน)
func audit(r *http.Request, u *User, action, detail string) {
	name := "-"
	if u != nil { if name = u.Name; name == "" { name = "เครื่องนี้" } }
	ip := "-"
	if r != nil { ip, _, _ = net.SplitHostPort(r.RemoteAddr) }
	clean := strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")
	line := fmt.Sprintf("%s\t%s\t%s\t%s\t%s\n", time.Now().Format(time.RFC3339), clean.Replace(name), ip, action, clean.Replace(detail))
	auditMu.Lock(); defer auditMu.Unlock()
	p := filepath.Join(dir, "audit.log")
	if s, err := os.Stat(p); err == nil && s.Size() > 5<<20 { os.Rename(p, p+".1") }
	if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600); err == nil { f.WriteString(line); f.Close() }
}

// auditOnce กันบันทึกซ้ำถี่ๆ (เช่น เปิดดูกล้องเดิม) ภายใน 10 นาที
func auditOnce(r *http.Request, u *User, action, detail string) {
	k := action + "|" + detail
	if u != nil { k += "|" + u.Name }
	auditMu.Lock()
	t, ok := auditSeen[k]
	if !ok || time.Since(t) > 10*time.Minute { auditSeen[k] = time.Now() }
	auditMu.Unlock()
	if !ok || time.Since(t) > 10*time.Minute { audit(r, u, action, detail) }
}

func auditRows() [][]string {
	auditMu.Lock(); defer auditMu.Unlock()
	p := filepath.Join(dir, "audit.log")
	var all []string
	for _, f := range []string{p + ".1", p} {
		if b, err := os.ReadFile(f); err == nil { all = append(all, strings.Split(strings.TrimSpace(string(b)), "\n")...) }
	}
	if len(all) > 1000 { all = all[len(all)-1000:] }
	rows := [][]string{}
	for i := len(all) - 1; i >= 0; i-- {
		if f := strings.Split(all[i], "\t"); len(f) == 5 { rows = append(rows, f) }
	}
	return rows
}

func auditList(w http.ResponseWriter, r *http.Request) {
	if u := current(r); u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	if r.URL.Query().Get("csv") != "1" { reply(w, auditRows()); return }
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="activity-log.csv"`)
	w.Write([]byte("\xef\xbb\xbf"))
	c := csv.NewWriter(w)
	safe := func(s string) string { if s != "" && strings.ContainsAny(s[:1], "=+-@") { return "'" + s }; return s }
	c.Write([]string{"time", "user", "ip", "action", "detail"})
	for _, f := range auditRows() { c.Write([]string{f[0], safe(f[1]), f[2], f[3], safe(f[4])}) }
	c.Flush()
}
