package main

import (
	"bytes"; "io"; "net/http"; "os"; "path/filepath"; "regexp"; "strings"
)

type Pin struct { Cam string; X, Y float64 }
type Plan struct { ID, Name, File string; Pins []Pin }

// findCam หากล้องโดยผู้เรียกถือ mu อยู่แล้ว
func findCam(id string) (c Camera) {
	for _, x := range db.Cameras { if x.ID == id { return x } }
	return
}

func planUpload(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	if r.Method != "POST" || u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" || len([]rune(name)) > 60 { http.Error(w, "ใส่ชื่อแผนผัง", 400); return }
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 6<<20))
	ext := ""
	switch {
	case err == nil && bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")): ext = ".png"
	case err == nil && bytes.HasPrefix(b, []byte("\xff\xd8\xff")): ext = ".jpg"
	}
	if ext == "" { http.Error(w, "ไฟล์ต้องเป็นภาพ PNG หรือ JPG ไม่เกิน 6 MB", 400); return }
	id := "p" + rnd(6)
	os.MkdirAll(filepath.Join(dir, "plans"), 0700)
	if os.WriteFile(filepath.Join(dir, "plans", id+ext), b, 0600) != nil { http.Error(w, "บันทึกไฟล์ไม่ได้", 500); return }
	mu.Lock(); db.Plans = append(db.Plans, Plan{ID: id, Name: name, File: id + ext}); save(); mu.Unlock()
	audit(r, u, "plan-add", name)
	reply(w, map[string]string{"id": id})
}

var planRx = regexp.MustCompile(`^p[0-9a-f]+$`)

func planImage(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/plan/")
	if current(r) == nil || !planRx.MatchString(id) { http.NotFound(w, r); return }
	mu.Lock(); f := ""
	for _, p := range db.Plans { if p.ID == id { f = p.File } }
	mu.Unlock()
	if f == "" { http.NotFound(w, r); return }
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeFile(w, r, filepath.Join(dir, "plans", f))
}
