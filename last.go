package main

import (
	"io"; "net/http"; "os"; "path/filepath"; "strings"; "sync"; "time"
)

func lastPath(id string) string { return filepath.Join(dir, "last", id+".mp4") }

type retry struct { n int; next time.Time; url string }

var keepRetry = map[string]retry{} // ใช้เฉพาะใน keepAll ซึ่งไม่ทำงานซ้อนกัน

// keepAll เก็บภาพล่าสุดของกล้องที่ออนไลน์ ทีละไม่เกิน 4 ตัว
// กล้องที่ดึงไม่ได้จะเว้นช่วงนานขึ้น (สูงสุด 30 นาที) กันรหัสผิดซ้ำจนกล้องล็อก
func keepAll() {
	if !engineReady.Load() { return }
	cams := cameras()
	mu.Lock(); off := map[string]bool{}; for id := range down { off[id] = true }; mu.Unlock()
	var wg sync.WaitGroup
	var m sync.Mutex
	slots := make(chan struct{}, 4)
	live := map[string]retry{}
	for _, c := range cams {
		r := keepRetry[c.ID]
		if r.url != c.URL { r = retry{url: c.URL} }
		m.Lock(); live[c.ID] = r; m.Unlock()
		if off[c.ID] || time.Now().Before(r.next) { continue }
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			guard("last", func() {
				if keep(c.ID) { r = retry{url: c.URL} } else { r.n++; r.next = time.Now().Add(min(time.Minute<<min(r.n, 5), 30*time.Minute)) }
				m.Lock(); live[c.ID] = r; m.Unlock()
			})
		})
	}
	wg.Wait()
	keepRetry = live
}

// keep เก็บภาพล่าสุด 1 เฟรมของกล้อง (เขียนทับของเดิม ถ้าดึงไม่ได้จะคงภาพเก่าไว้)
func keep(id string) bool {
	res, err := (&http.Client{Timeout: 15 * time.Second}).Get(engineAPI + "/frame.mp4?src=" + id)
	if err != nil { return false }
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 20<<20))
	if err != nil || res.StatusCode != 200 || len(b) == 0 { return false }
	os.MkdirAll(filepath.Join(dir, "last"), 0700)
	writeFile(lastPath(id), b)
	return true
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
