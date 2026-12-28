package main

import (
	"fmt"; "net"; "net/url"; "regexp"; "strings"
)

// Recorder คือเครื่องบันทึก (DVR/NVR) ที่มีหลายช่อง กล้องแต่ละช่องผูกกับเครื่องนี้ผ่าน Camera.NVR
type Recorder struct {
	ID, Name, Brand, IP, User, Pass string
	Channels                        int
}

var hostRx = regexp.MustCompile(`^[A-Za-z0-9.\-]{1,100}$`)

func chURL(r Recorder, n int) string {
	path := fmt.Sprintf("/Streaming/Channels/%d02", n)
	if r.Brand == "dahua" { path = fmt.Sprintf("/cam/realmonitor?channel=%d&subtype=1", n) }
	u := url.URL{Scheme: "rtsp", User: url.UserPassword(r.User, r.Pass), Host: net.JoinHostPort(r.IP, "554")}
	return u.String() + path
}

func checkRecorder(r Recorder) string {
	switch {
	case strings.TrimSpace(r.Name) == "" || r.User == "": return "ใส่ชื่อและชื่อผู้ใช้"
	case !hostRx.MatchString(r.IP): return "IP ไม่ถูกต้อง"
	case r.Brand != "hik" && r.Brand != "dahua": return "รองรับเฉพาะ Hikvision และ Dahua"
	case r.Channels < 1 || r.Channels > 64: return "จำนวนช่อง 1–64"
	}
	return ""
}

func addChannels(r Recorder, from int) {
	for n := from; n <= r.Channels; n++ {
		db.Cameras = append(db.Cameras, Camera{ID: "c" + rnd(6), Name: fmt.Sprintf("%s %d", r.Name, n), Group: r.Name, URL: chURL(r, n), User: r.User, Pass: r.Pass, NVR: r.ID, Ch: n})
	}
}

// recorderAction เรียกขณะถือ mu คืนข้อความผิดพลาด (ว่าง = สำเร็จ)
func recorderAction(q req) string {
	r := q.Recorder
	switch q.Action {
	case "addRecorder":
		if e := checkRecorder(r); e != "" { return e }
		r.ID = "r" + rnd(6)
		db.Recorders = append(db.Recorders, r)
		addChannels(r, 1)
	case "editRecorder":
		for i := range db.Recorders {
			o := &db.Recorders[i]
			if o.ID != q.ID { continue }
			n := *o
			n.Name, n.IP, n.User, n.Channels = r.Name, r.IP, r.User, r.Channels
			if r.Pass != "" { n.Pass = r.Pass }
			if e := checkRecorder(n); e != "" { return e }
			kept := db.Cameras[:0]
			for _, c := range db.Cameras {
				if c.NVR == n.ID {
					if c.Ch > n.Channels { forget(c); continue }
					if c.Group == o.Name { c.Group = n.Name }
					if strings.HasPrefix(c.Name, o.Name+" ") { c.Name = n.Name + c.Name[len(o.Name):] }
					delete(recFails, c.ID)
					if n.IP != o.IP { c.MAC = "" }
					c.URL, c.User, c.Pass = chURL(n, c.Ch), n.User, n.Pass
				}
				kept = append(kept, c)
			}
			db.Cameras = kept
			for ui := range db.Users {
				for gi, g := range db.Users[ui].Groups { if g == o.Name { db.Users[ui].Groups[gi] = n.Name } }
			}
			addChannels(n, o.Channels+1)
			*o = n
		}
	case "delRecorder":
		db.Recorders = append([]Recorder(nil), filterRec(db.Recorders, q.ID)...)
		kept := db.Cameras[:0]
		for _, c := range db.Cameras { if c.NVR != q.ID { kept = append(kept, c) } else { forget(c) } }
		forget(Camera{ID: q.ID})
		db.Cameras = kept
	}
	save(); startEngine()
	return ""
}

func filterRec(l []Recorder, id string) (o []Recorder) {
	for _, r := range l { if r.ID != id { o = append(o, r) } }
	return
}
