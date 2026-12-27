package main

import (
	"io"; "net/http"; "os"; "os/exec"; "path/filepath"; "regexp"; "strings"; "time"
)

// openUI เปิดเป็นหน้าต่างโปรแกรม (โหมดแอปของ Edge/Chrome) ถ้าไม่มีจึงเปิดเบราว์เซอร์ปกติ
func openUI() {
	const u = "http://localhost:8080"
	for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
		for _, p := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
			if exe := filepath.Join(root, p); root != "" {
				if _, err := os.Stat(exe); err == nil && exec.Command(exe, "--app="+u).Start() == nil { return }
			}
		}
	}
	exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Run()
}

func camByID(id string) (c Camera) {
	mu.Lock(); defer mu.Unlock()
	for _, x := range db.Cameras { if x.ID == id { c = x } }
	return
}

// snap บันทึกภาพไว้ที่ snapshots/ปี-เดือน-วัน/ชื่อกล้อง_เวลา_วัน-เดือน-ปี.jpg
func snap(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	c := camByID(r.URL.Query().Get("id"))
	if r.Method != "POST" || u == nil || u.Role == "viewer" || c.ID == "" || !canSee(u, c) || r.Header.Get("Content-Type") != "image/jpeg" { http.Error(w, "บันทึกภาพไม่ได้", 403); return }
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 10<<20))
	if err != nil { http.Error(w, "ภาพใหญ่เกินไป", 400); return }
	now := time.Now()
	d := filepath.Join(dir, "snapshots", now.Format("2006-01-02"))
	name := regexp.MustCompile(`[\\/:*?"<>|]`).ReplaceAllString(strings.TrimSpace(c.Name), "-") + "_" + now.Format("15-04-05_02-01-2006") + ".jpg"
	os.MkdirAll(d, 0700)
	if err := os.WriteFile(filepath.Join(d, name), b, 0600); err != nil { http.Error(w, err.Error(), 500); return }
	audit(r, u, "snapshot", c.Name)
	reply(w, filepath.Join(d, name))
}

