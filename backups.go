package main

import (
	"encoding/json"; "errors"; "io"; "net/http"; "os"; "path/filepath"; "regexp"; "sort"; "time"
)

// dailyBackup สำรอง data.json วันละไฟล์ เก็บ 7 วันล่าสุด (force = เขียนทับไฟล์ของวันนี้)
func dailyBackup(force bool) error {
	mu.Lock(); defer mu.Unlock()
	d := filepath.Join(dir, "backups")
	os.MkdirAll(d, 0700)
	p := filepath.Join(d, "data-"+time.Now().Format("20060102")+".json")
	if _, err := os.Stat(p); err == nil && !force { return nil }
	b, err := os.ReadFile(filepath.Join(dir, "data.json"))
	if os.IsNotExist(err) { return nil } // ยังไม่ได้ตั้งค่าอะไร
	if err == nil && !json.Valid(b) { err = errors.New("data.json เสียหาย") }
	if err == nil { err = writeFile(p, b) }
	if err != nil { return err }
	for _, pat := range []struct{ g string; keep int }{{"data-2*.json", 7}, {"restore-*.json", 3}} {
		fs, _ := filepath.Glob(filepath.Join(d, pat.g))
		for len(fs) > pat.keep { os.Remove(fs[0]); fs = fs[1:] }
	}
	return nil
}

var backupName = regexp.MustCompile(`^(data|restore)-[0-9-]+\.json$`)

func backups(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	if u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	if r.Method == "GET" {
		type row struct{ Name string; Size int64; Time string }
		out := []row{}
		fs, _ := filepath.Glob(filepath.Join(dir, "backups", "*.json"))
		sort.Sort(sort.Reverse(sort.StringSlice(fs)))
		for _, f := range fs { if s, err := os.Stat(f); err == nil && backupName.MatchString(s.Name()) { out = append(out, row{s.Name(), s.Size(), s.ModTime().Format(time.RFC3339)}) } }
		reply(w, out); return
	}
	var q req
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&q) != nil { http.Error(w, "คำขอไม่ถูกต้อง", 400); return }
	if q.Action == "now" { if err := dailyBackup(true); err != nil { http.Error(w, "สำรองข้อมูลไม่ได้", 500); return }; audit(r, u, "backup", ""); reply(w, true); return }
	if q.Action != "restore" || !backupName.MatchString(q.Name) { http.Error(w, "คำขอไม่ถูกต้อง", 400); return }
	b, err := os.ReadFile(filepath.Join(dir, "backups", q.Name))
	if err != nil { http.Error(w, "ไม่พบไฟล์สำรอง", 404); return }
	var t DB
	if json.Unmarshal(b, &t) != nil { http.Error(w, "ไฟล์สำรองเสียหาย", 400); return }
	hasAdmin := false
	for _, x := range t.Users { hasAdmin = hasAdmin || x.Role == "admin" }
	if !hasAdmin { http.Error(w, "ไฟล์สำรองไม่มีบัญชีผู้ดูแล", 400); return }
	mu.Lock()
	if cur, err := os.ReadFile(filepath.Join(dir, "data.json")); err == nil { os.WriteFile(filepath.Join(dir, "backups", "restore-"+time.Now().Format("20060102-150405")+".json"), cur, 0600) }
	db = t
	applySettings(); save(); startEngine()
	mu.Unlock()
	audit(r, u, "restore", q.Name)
	reply(w, true)
}
