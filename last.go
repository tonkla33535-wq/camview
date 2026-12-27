package main

import (
	"io"; "net/http"; "os"; "path/filepath"; "strings"; "time"
)

func lastPath(id string) string { return filepath.Join(dir, "last", id+".mp4") }

// keep เก็บภาพล่าสุด 1 เฟรมของกล้อง (เขียนทับของเดิม ถ้าดึงไม่ได้จะคงภาพเก่าไว้)
func keep(id string) {
	res, err := (&http.Client{Timeout: 15 * time.Second}).Get("http://127.0.0.1:1984/api/frame.mp4?src=" + id)
	if err != nil { return }
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 20<<20))
	if err != nil || res.StatusCode != 200 || len(b) == 0 { return }
	os.MkdirAll(filepath.Join(dir, "last"), 0700)
	os.WriteFile(lastPath(id), b, 0600)
}

func lastTime(id string) int64 {
	if s, err := os.Stat(lastPath(id)); err == nil { return s.ModTime().Unix() }
	return 0
}

func serveLast(w http.ResponseWriter, r *http.Request) {
	c := camByID(strings.TrimPrefix(r.URL.Path, "/last/"))
	if u := current(r); u == nil || c.ID == "" || !canSee(u, c) { http.NotFound(w, r); return }
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, lastPath(c.ID))
}
