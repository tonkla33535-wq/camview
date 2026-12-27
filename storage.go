package main

import (
	"io/fs"; "net/http"; "os"; "path/filepath"
)

const capGB, keepDays = 20, 7

type camUse struct {
	ID    string `json:"id"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
	First string `json:"first"`
	Last  string `json:"last"`
}

func dirSize(p string) (n int64) {
	filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() { if i, e := d.Info(); e == nil { n += i.Size() } }
		return nil
	})
	return
}

// storage สรุปพื้นที่ที่ไฟล์บันทึกของแต่ละกล้องใช้ (เฉพาะผู้ดูแล)
func storage(w http.ResponseWriter, r *http.Request) {
	if u := current(r); u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	res := []camUse{}
	ds, _ := os.ReadDir(filepath.Join(recRoot()))
	for _, d := range ds {
		if !d.IsDir() { continue }
		c := camUse{ID: d.Name()}
		fs, _ := os.ReadDir(filepath.Join(recRoot(), d.Name()))
		for _, f := range fs {
			if i, err := f.Info(); err == nil && !f.IsDir() {
				c.Files++; c.Bytes += i.Size()
				if c.First == "" { c.First = f.Name() }
				c.Last = f.Name()
			}
		}
		if c.Files > 0 { res = append(res, c) }
	}
	free, total := diskFree(recRoot())
	reply(w, map[string]any{"cams": res, "snap": dirSize(filepath.Join(dir, "snapshots")), "free": free, "total": total, "capGB": capGBV.Load(), "days": keepDaysV.Load()})
}
