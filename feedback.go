package main

import (
	"encoding/csv"; "net/http"; "slices"; "strings"; "time"
)

type Feedback struct {
	ID     string `json:"id"`
	Time   string `json:"time"`
	User   string `json:"user"`
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Camera string `json:"camera"`
	Done   bool   `json:"done"`
}

// addFeedback เรียกขณะถือ mu
func addFeedback(u *User, q req) string {
	t := strings.TrimSpace(q.Text)
	if t == "" || len([]rune(t)) > 1000 { return "พิมพ์ข้อความ 1–1000 ตัวอักษร" }
	if !slices.Contains([]string{"bug", "idea", "praise", "other"}, q.Kind) { return "เลือกประเภท" }
	if len(db.Feedback) >= 500 { return "รายการเต็ม ให้ผู้ดูแลลบรายการเก่าก่อน" }
	name := u.Name
	if name == "" { name = "เครื่องนี้" }
	db.Feedback = append(db.Feedback, Feedback{rnd(6), time.Now().Format(time.RFC3339), name, q.Kind, t, q.Camera.Name, false})
	save()
	return ""
}

func feedbackCSV(w http.ResponseWriter, r *http.Request) {
	if u := current(r); u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="feedback.csv"`)
	w.Write([]byte("\xef\xbb\xbf"))
	c := csv.NewWriter(w)
	safe := func(s string) string { if s != "" && strings.ContainsAny(s[:1], "=+-@\t\r") { return "'" + s }; return s }
	c.Write([]string{"เวลา", "ผู้ส่ง", "ประเภท", "กล้อง", "ข้อความ", "เสร็จแล้ว"})
	mu.Lock(); defer mu.Unlock()
	for _, f := range db.Feedback { c.Write([]string{f.Time, safe(f.User), f.Kind, safe(f.Camera), safe(f.Text), map[bool]string{true: "ใช่", false: ""}[f.Done]}) }
	c.Flush()
}
