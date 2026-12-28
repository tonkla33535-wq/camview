package main

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Health คือผลตรวจว่ากล้องใช้งานได้ไหม และถ้าไม่ได้ น่าจะเพราะอะไร (หน้าเว็บแปลง State เป็นข้อความ)
type Health struct {
	ID       string
	State    string // ok, password, path, reply, hung, stale, refused, busy, other, othernet, gone
	Since    string // หลุดตั้งแต่เมื่อไหร่ (ว่าง = ไม่ได้หลุด)
	Drops    int    // จำนวนครั้งที่หลุดใน 7 วัน
	Last     int64  // เวลาของภาพล่าสุด
	RecFails int    // บันทึกไม่สำเร็จติดกันกี่ครั้ง
}

type seenState struct {
	t     time.Time
	state string
}

const staleAfter = 45 * time.Minute // นานกว่าช่วงเว้นสูงสุดของ keepAll

var (
	healthMu    sync.Mutex // ตรวจทีละรอบ เปิดหลายหน้าพร้อมกันจะไม่ถามกล้องซ้ำ
	cacheMu     sync.Mutex
	healthCache = map[string]seenState{}
	startedAt   = time.Now()
)

func answers(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err == nil {
		c.Close()
	}
	return err == nil || strings.Contains(err.Error(), "refused") // ปฏิเสธ = มีเครื่องเปิดอยู่
}

// whyDown หาสาเหตุที่ต่อพอร์ตภาพไม่ได้
func whyDown(c Camera, err error, arp func() map[string]string) string {
	host := camHost(c)
	if hw := arp()[host]; host != "" && hw != "" && c.MAC != "" && hw != c.MAC {
		return "other"
	}
	if strings.Contains(err.Error(), "refused") {
		return "refused"
	}
	x, e := url.Parse(c.URL)
	if e != nil {
		return "gone"
	}
	try := []string{net.JoinHostPort(x.Hostname(), "80")}
	if c.Onvif != "" {
		a := c.Onvif
		if _, _, e := net.SplitHostPort(a); e != nil {
			a = net.JoinHostPort(a, "80")
		}
		if a != try[0] {
			try = append(try, a)
		}
	}
	for _, a := range try {
		if answers(a) {
			return "busy"
		}
	}
	if ip := net.ParseIP(host); ip != nil && !onLAN(ip) {
		return "othernet"
	}
	return "gone"
}

// askPicture ขอรายละเอียดภาพหนึ่งครั้ง รหัสผิดจะไม่ถามซ้ำใน 10 นาที แม้กดตรวจใหม่ (กล้องนับครั้งแล้วล็อก)
func askPicture(raw string, fresh bool) string {
	cacheMu.Lock()
	v, ok := healthCache[raw]
	cacheMu.Unlock()
	if ok {
		if age := time.Since(v.t); (v.state == "password" && age < 10*time.Minute) || (!fresh && age < time.Minute) {
			return v.state
		}
	}
	state := "ok"
	if strings.HasPrefix(raw, "rtsp://") { // แบบอื่นตรวจได้แค่ว่าต่อถึง
		switch code, _, err := rtspDescribe(raw); {
		case err != nil:
			state = "hung"
		case code == 200:
		case code == 401 || code == 403:
			state = "password"
		case code == 404:
			state = "path"
		default:
			state = "reply"
		}
	}
	cacheMu.Lock()
	healthCache[raw] = seenState{time.Now(), state}
	cacheMu.Unlock()
	return state
}

func healthCollect(fresh bool) []Health {
	healthMu.Lock()
	defer healthMu.Unlock()
	cams := cameras()
	keep := map[string]bool{}
	hosts := map[string][]int{}
	for i, c := range cams {
		keep[c.URL] = true
		hosts[hostPort(c.URL)] = append(hosts[hostPort(c.URL)], i)
	}
	for k, v := range healthCache {
		if !keep[k] && time.Since(v.t) > 10*time.Minute {
			delete(healthCache, k)
		}
	}
	arp := sync.OnceValue(arpTable)
	out := make([]Health, len(cams))
	var wg sync.WaitGroup
	for a, l := range hosts {
		wg.Go(func() {
			guard("health", func() {
				conn, err := net.DialTimeout("tcp", a, 4*time.Second)
				if err != nil {
					s := whyDown(cams[l[0]], err, arp)
					for _, i := range l {
						out[i].State = s
					}
					return
				}
				conn.Close()
				same := make([]Camera, len(l))
				for n, i := range l {
					same[n] = cams[i]
				}
				pinged(same, true)
				hung := 0
				for _, i := range l { // ช่องของเครื่องบันทึกเดียวกันถามทีละช่อง
					if hung < 2 {
						out[i].State = askPicture(cams[i].URL, fresh)
					} else {
						out[i].State = "hung"
					}
					if out[i].State == "hung" {
						hung++
					}
				}
			})
		})
	}
	wg.Wait()
	week := time.Now().Add(-7 * 24 * time.Hour)
	mu.Lock()
	defer mu.Unlock()
	for i, c := range cams {
		h := &out[i]
		h.ID, h.Last, h.RecFails = c.ID, lastTime(c.ID), recFails[c.ID]
		id, _ := outageKey(c)
		steady := startedAt
		for _, o := range db.Outages {
			if o.Cam != id {
				continue
			}
			if o.To == "" {
				h.Since = o.From
			}
			if t, err := time.Parse(time.RFC3339, o.From); err == nil && t.After(week) {
				h.Drops++
			}
			if t, err := time.Parse(time.RFC3339, o.To); err == nil && t.After(steady) {
				steady = t
			}
		}
		if h.State == "ok" && h.Last > 0 && time.Since(steady) > staleAfter && time.Since(time.Unix(h.Last, 0)) > staleAfter {
			h.State = "stale" // ตอบทุกอย่างแต่ไม่ได้ภาพมานานแล้ว
		}
	}
	return out
}

func healthH(w http.ResponseWriter, r *http.Request) {
	if u := current(r); u == nil || u.Role != "admin" {
		http.Error(w, "เฉพาะผู้ดูแล", 403)
		return
	}
	reply(w, healthCollect(r.URL.Query().Get("fresh") == "1"))
}
