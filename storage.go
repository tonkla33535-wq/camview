package main

import (
	"io/fs"; "net/http"; "os"; "path/filepath"; "strings"; "time"
)

const capGB, keepDays = 20, 7

type camUse struct {
	ID    string `json:"id"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
	First string `json:"first"`
	Last  string `json:"last"`
	PerDay int64 `json:"perDay"` // ไบต์ต่อวันที่วัดจากคลิปจริง (0 = ยังวัดไม่ได้)
}

func dirSize(p string) (n int64) {
	filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() { if i, e := d.Info(); e == nil { n += i.Size() } }
		return nil
	})
	return
}

// perDay ประมาณพื้นที่ต่อวันจากขนาดและความยาวของคลิปจริง (เวลาเริ่มอยู่ในชื่อไฟล์ เวลาจบคือเวลาแก้ไขล่าสุด)
func perDay(l []fs.FileInfo) int64 {
	var size int64
	var secs float64
	for _, i := range l[max(0, len(l)-600):] {
		at, err := time.ParseInLocation("20060102-150405", strings.TrimSuffix(i.Name(), ".mp4"), time.Local)
		d := i.ModTime().Sub(at).Seconds()
		if err != nil || d < 30 || d > 600 { continue } // คลิปละไม่เกิน 5 นาที นอกช่วงนี้คือไฟล์ที่คัดลอกมา
		size += i.Size(); secs += d
	}
	if secs < 60 { return 0 }
	return int64(float64(size) / secs * 86400)
}

// storage สรุปพื้นที่ที่ไฟล์บันทึกของแต่ละกล้องใช้ (เฉพาะผู้ดูแล)
func storage(w http.ResponseWriter, r *http.Request) {
	if u := current(r); u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	res := []camUse{}
	ds, _ := os.ReadDir(filepath.Join(recRoot()))
	for _, d := range ds {
		if !d.IsDir() { continue }
		c := camUse{ID: d.Name()}
		clips := []fs.FileInfo{}
		es, _ := os.ReadDir(filepath.Join(recRoot(), d.Name()))
		for _, f := range es {
			if i, err := f.Info(); err == nil && !f.IsDir() {
				c.Files++; c.Bytes += i.Size()
				if c.First == "" { c.First = f.Name() }
				c.Last = f.Name(); clips = append(clips, i)
			}
		}
		c.PerDay = perDay(clips)
		if len(clips) > 0 && camByID(c.ID).Motion { // เก็บเฉพาะตอนเคลื่อนไหว: ใช้พื้นที่จริงต่อเวลาจริง
			c.PerDay = 0
			if d := time.Since(clips[0].ModTime()).Hours() / 24; d >= 1 { c.PerDay = int64(float64(c.Bytes) / d) }
		}
		if c.Files > 0 { res = append(res, c) }
	}
	free, total := diskFree(recRoot())
	reply(w, map[string]any{"cams": res, "snap": dirSize(filepath.Join(dir, "snapshots")), "free": free, "total": total, "capGB": capGBV.Load(), "days": keepDaysV.Load()})
}
