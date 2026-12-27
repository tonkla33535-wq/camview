package main

import (
	"context"; "io"; "net"; "net/http"; "net/url"; "os"; "path/filepath"; "slices"; "strings"; "time"
)

var down = map[string]bool{}
var recording = map[string]context.CancelFunc{}

// watch ตรวจว่ากล้องออนไลน์ คุมการบันทึก และลบไฟล์เก่า
func watch() {
	for n := 0; ; n++ {
		full := false
		if f, _ := diskFree(recRoot()); f > 0 && f < 1<<30 { full = true } // ดิสก์เหลือน้อยกว่า 1 GB: หยุดเริ่มบันทึกใหม่ กันเครื่องค้าง
		mu.Lock()
		cams := slices.Clone(db.Cameras)
		want := map[string]bool{}
		for _, c := range cams {
			want[c.ID] = c.Rec
			if c.Rec && recording[c.ID] == nil && !full {
				ctx, stop := context.WithTimeout(context.Background(), 5*time.Minute)
				recording[c.ID] = stop
				go record(ctx, c.ID)
			}
		}
		for id, stop := range recording { if !want[id] { stop() } }
		mu.Unlock()
		if n%10 == 0 {
			for _, c := range cams { go ping(c) }
			clean()
		}
		if n%30 == 5 { for _, c := range cams { go keep(c.ID) } }
		if n == 3 || n%1800 == 7 { go dailyBackup(false) }
		if n%10 == 9 { notifyDue() }
		time.Sleep(2 * time.Second)
	}
}

func ping(c Camera) {
	u, err := url.Parse(c.URL)
	if err != nil { return }
	port := u.Port()
	if port == "" { port = map[string]string{"rtsp": "554", "rtsps": "322", "http": "80", "https": "443"}[u.Scheme] }
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(u.Hostname(), port), 4*time.Second)
	if err == nil { conn.Close() }
	mu.Lock()
	down[c.ID] = err != nil
	id, name := outageKey(c)
	if err != nil { openOutage(id, name) } else { closeOutage(id) }
	mu.Unlock()
}

func record(ctx context.Context, id string) {
	defer func() { mu.Lock(); recording[id](); delete(recording, id); mu.Unlock() }()
	r, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:1984/api/stream.mp4?src="+id, nil)
	res, err := http.DefaultClient.Do(r)
	if err != nil || res.StatusCode != 200 {
		if err == nil { res.Body.Close() }
		time.Sleep(10 * time.Second); return
	}
	defer res.Body.Close()
	d := filepath.Join(recRoot(), id)
	os.MkdirAll(d, 0700)
	name := filepath.Join(d, time.Now().Format("20060102-150405")+".mp4")
	f, err := os.Create(name)
	if err != nil { time.Sleep(10 * time.Second); return }
	n, _ := io.Copy(f, res.Body)
	f.Close()
	if n == 0 { os.Remove(name); time.Sleep(10 * time.Second) }
}

// clean เก็บไว้ไม่เกิน 7 วัน และไม่เกิน 20 GB
func clean() {
	files, _ := filepath.Glob(filepath.Join(recRoot(), "*", "*.mp4"))
	slices.SortFunc(files, func(a, b string) int { return strings.Compare(filepath.Base(a), filepath.Base(b)) })
	var total int64
	for _, f := range files { if s, err := os.Stat(f); err == nil { total += s.Size() } }
	for _, f := range files {
		s, err := os.Stat(f)
		if err == nil && (total > capGBV.Load()<<30 || time.Since(s.ModTime()) > time.Duration(keepDaysV.Load())*24*time.Hour) && os.Remove(f) == nil { total -= s.Size() }
	}
}
