package main

import (
	"archive/zip"; "encoding/json"; "io"; "net/http"; "net/url"; "os"; "path/filepath"; "regexp"; "strings"; "time"
)

var recName = regexp.MustCompile(`^rec/c[0-9a-f]+/\d{8}-\d{6}\.mp4$`)

func export(w http.ResponseWriter, r *http.Request) {
	if u := current(r); u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	audit(r, current(r), "export", r.URL.RawQuery)
	w.Header().Set("Content-Disposition", `attachment; filename="camview-backup-`+time.Now().Format("20060102-1504")+`.zip"`)
	z := zip.NewWriter(w)
	defer z.Close()
	add := func(name, path string) {
		f, err := os.Open(path)
		if err != nil { return }
		defer f.Close()
		if o, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store}); err == nil { io.Copy(o, f) }
	}
	files, _ := filepath.Glob(filepath.Join(recRoot(), "*", "*.mp4"))
	for _, f := range files { if n, err := filepath.Rel(recRoot(), f); err == nil { add("rec/"+filepath.ToSlash(n), f) } }
	if r.URL.Query().Get("settings") == "1" {
		mu.Lock(); b, _ := json.Marshal(map[string]any{"Cameras": db.Cameras, "Users": db.Users, "Recorders": db.Recorders}); mu.Unlock()
		if o, err := z.Create("cameras.json"); err == nil { o.Write(b) }
	}
}

// restore เพิ่มเฉพาะไฟล์บันทึกและกล้องที่ยังไม่มี ไม่แตะบัญชีผู้ใช้
func restore(w http.ResponseWriter, r *http.Request) {
	if u := current(r); r.Method != "POST" || u == nil || u.Role != "admin" || r.Header.Get("Content-Type") != "application/zip" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	audit(r, current(r), "import", "")
	tmp, err := os.CreateTemp(dir, "import-*.zip")
	if err != nil { http.Error(w, err.Error(), 500); return }
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	size, err := io.Copy(tmp, r.Body)
	if err != nil { http.Error(w, "รับไฟล์ไม่ครบ (พื้นที่เต็ม?)", 500); return }
	z, err := zip.NewReader(tmp, size)
	if err != nil { http.Error(w, "ไม่ใช่ไฟล์ zip ที่ถูกต้อง", 400); return }
	files, cams := 0, 0
	for _, e := range z.File {
		if e.Name == "cameras.json" {
			var in struct{ Cameras []Camera; Users []User; Recorders []Recorder }
			f, err := e.Open()
			if err != nil { continue }
			json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&in); f.Close()
			mu.Lock()
			have := map[string]bool{}
			for _, c := range db.Cameras { have[c.ID] = true }
			for _, c := range in.Cameras {
				x, err := url.Parse(c.URL)
				if have[c.ID] || err != nil || x.Host == "" || !strings.Contains(" rtsp rtsps http https ", " "+x.Scheme+" ") || !regexp.MustCompile(`^c[0-9a-f]+$`).MatchString(c.ID) { continue }
				c.Rec = false
				db.Cameras = append(db.Cameras, c); cams++
			}
			haveR := map[string]bool{}
			for _, x := range db.Recorders { haveR[x.ID] = true }
			for _, x := range in.Recorders { if !haveR[x.ID] && regexp.MustCompile(`^r[0-9a-f]+$`).MatchString(x.ID) && checkRecorder(x) == "" { db.Recorders = append(db.Recorders, x) } }
			users, recs := 0, len(db.Recorders)-len(haveR)
			for _, x := range in.Users {
				if x.Name != "" && find(x.Name) == nil && (x.Role == "admin" || x.Role == "operator" || x.Role == "viewer") { db.Users = append(db.Users, x); users++ }
			}
			if users > 0 || cams > 0 || recs > 0 { save() }
			if cams > 0 { startEngine() }
			mu.Unlock()
		}
		if !recName.MatchString(e.Name) { continue }
		path := filepath.Join(recRoot(), filepath.FromSlash(strings.TrimPrefix(e.Name, "rec/")))
		os.MkdirAll(filepath.Dir(path), 0700)
		in, err := e.Open()
		if err != nil { continue }
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			_, err = io.Copy(out, in); out.Close()
			if err == nil { files++ } else { os.Remove(path) }
		}
		in.Close()
	}
	reply(w, map[string]int{"files": files, "cameras": cams})
}
