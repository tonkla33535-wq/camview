package main

import (
	"log"
	"net"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// หากล้องที่ IP เปลี่ยน: จำเลขประจำการ์ดเครือข่าย (MAC) ของกล้องตอนใช้งานได้
// พอกล้องหาย จะดูในเครือข่ายเดียวกันว่า MAC นั้นไปอยู่ IP ไหน แล้วลองเปิดภาพหนึ่งครั้งก่อนเปลี่ยนให้

var macRx = regexp.MustCompile(`(?m)(\d+\.\d+\.\d+\.\d+)\)?\s.*?((?:[0-9a-fA-F]{1,2}[:-]){5}[0-9a-fA-F]{1,2})`)

func parseARP(s string) map[string]string {
	out := map[string]string{}
	for _, m := range macRx.FindAllStringSubmatch(s, -1) {
		hw, err := net.ParseMAC(m[2])
		if err != nil || hw[0]&1 == 1 || hw.String() == "00:00:00:00:00:00" { // broadcast/multicast หรือยังไม่รู้
			continue
		}
		out[m[1]] = hw.String()
	}
	return out
}

// arpTable อ่านตาราง IP → MAC ของเครื่องนี้ (ตัวแปรเพื่อให้ทดสอบได้)
var arpTable = func() map[string]string {
	if runtime.GOOS == "linux" {
		b, _ := os.ReadFile("/proc/net/arp")
		return parseARP(string(b))
	}
	c := exec.Command("arp", "-a")
	hideWindow(c)
	b, _ := c.Output()
	return parseARP(string(b))
}

// sweep แตะทุก IP ในวง /24 เดียวกับ ip เพื่อให้เครื่องนี้รู้ MAC (เฉพาะวงที่เครื่องนี้ต่ออยู่)
var sweep = func(ip, port string) {
	a := net.ParseIP(ip).To4()
	if a == nil || !onLAN(a) {
		return
	}
	slots := make(chan struct{}, 64)
	var wg sync.WaitGroup
	for i := 1; i < 255; i++ {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if c, err := net.DialTimeout("tcp", net.JoinHostPort(net.IPv4(a[0], a[1], a[2], byte(i)).String(), port), 700*time.Millisecond); err == nil {
				c.Close()
			}
		})
	}
	wg.Wait()
}

func onLAN(ip net.IP) bool {
	as, _ := net.InterfaceAddrs()
	for _, a := range as {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && ip.IsPrivate() && n.Contains(ip) {
			return true
		}
	}
	return false
}

var streamOK = func(raw string) bool {
	code, _, err := rtspDescribe(raw)
	return err == nil && code == 200
}

func camHost(c Camera) string {
	x, err := url.Parse(c.URL)
	if err != nil || net.ParseIP(x.Hostname()).To4() == nil {
		return ""
	}
	return x.Hostname()
}

type moveTry struct {
	n    int
	next time.Time
}

var moveNext = map[string]moveTry{} // IP เดิม+MAC → ลองครั้งต่อไป (ใช้เฉพาะใน followMoved ซึ่งไม่ทำงานซ้อนกัน)
var moveTried = map[string]bool{}

func followMoved() {
	type dev struct {
		old, mac, port, url string
		now                 string // MAC ที่ตอบอยู่ที่ IP เดิม (ว่าง = ไม่มีใครตอบ)
	}
	table := arpTable()
	lost := map[string]dev{}
	owner := map[string]string{}
	clash := map[string]bool{}
	mu.Lock()
	changed := false
	for i := range db.Cameras {
		c := &db.Cameras[i]
		h := camHost(*c)
		if h == "" {
			continue
		}
		hw := table[h]
		if down[c.ID] || missed[c.ID] > 0 {
			hw = ""
		}
		if hw != "" && c.MAC == "" {
			c.MAC, changed = hw, true
		}
		if c.MAC == "" {
			continue
		}
		if o := owner[c.MAC]; o != "" && o != h { // ตัวขยายสัญญาณบางรุ่นใช้ MAC เดียวกับกล้องทุกตัวที่อยู่หลังมัน
			clash[c.MAC] = true
		}
		owner[c.MAC] = h
		// หาย หรือมีเครื่องอื่นมาใช้ IP นี้แทน (ไฟดับแล้วเราเตอร์แจก IP สลับกัน ภาพจะขึ้นผิดกล้อง)
		if down[c.ID] || (hw != "" && hw != c.MAC) {
			_, port, _ := net.SplitHostPort(hostPort(c.URL))
			lost[h+" "+c.MAC] = dev{h, c.MAC, port, c.URL, hw}
		}
	}
	if changed {
		save()
	}
	mu.Unlock()
	for k := range moveNext {
		if _, ok := lost[k]; !ok {
			delete(moveNext, k)
		}
	}
	for k, d := range lost {
		if clash[d.mac] {
			if d.now != "" {
				adoptMAC(d.old, d.mac, d.now)
			}
			continue
		}
		t := moveNext[k]
		if time.Now().Before(t.next) || !strings.HasPrefix(d.url, "rtsp") {
			continue
		}
		t.n++
		t.next = time.Now().Add(min(time.Duration(t.n)*5*time.Minute, 30*time.Minute))
		moveNext[k] = t
		sweep(d.old, d.port)
		found := []string{}
		for ip, hw := range arpTable() {
			if hw == d.mac && ip != d.old {
				found = append(found, ip)
			}
		}
		if len(found) == 0 && d.now != "" && owner[d.now] == "" { // ไม่ใช่กล้องอื่นของเรา: เปลี่ยนเครื่องใหม่ที่ IP เดิม
			adoptMAC(d.old, d.mac, d.now)
			continue
		}
		if len(found) != 1 || !hostRx.MatchString(found[0]) {
			continue
		}
		now := found[0]
		try, err := changeURL(d.url, now, "", "")
		if err != nil || moveTried[try] {
			continue
		}
		if !streamOK(try) {
			if c, err := net.DialTimeout("tcp", net.JoinHostPort(now, d.port), 2*time.Second); err == nil { // ตอบแต่ไม่ให้ดู: ไม่ลองรหัสซ้ำ
				c.Close()
				moveTried[try] = true
			}
			continue
		}
		moveCam(d.old, now, d.mac)
	}
}

func adoptMAC(host, old, now string) {
	mu.Lock()
	defer mu.Unlock()
	for i := range db.Cameras {
		if c := &db.Cameras[i]; camHost(*c) == host && c.MAC == old {
			c.MAC = now
		}
	}
	save()
}

// moveCam เปลี่ยน IP ของทุกกล้องและเครื่องบันทึกที่อยู่บนอุปกรณ์เดียวกัน
func moveCam(old, now, mac string) {
	mu.Lock()
	names := []string{}
	for i := range db.Cameras {
		c := &db.Cameras[i]
		if camHost(*c) != old || c.MAC != mac {
			continue
		}
		u, err := changeURL(c.URL, now, "", "")
		if err != nil {
			continue
		}
		c.URL = u
		if c.HD != "" {
			if c.HD, err = changeURL(c.HD, now, "", ""); err != nil {
				c.HD = ""
			}
		}
		if h, p, err := net.SplitHostPort(c.Onvif); err == nil && h == old {
			c.Onvif = net.JoinHostPort(now, p)
		}
		for j := range db.Recorders {
			if db.Recorders[j].ID == c.NVR && db.Recorders[j].IP == old {
				db.Recorders[j].IP = now
			}
		}
		delete(recFails, c.ID)
		if len(names) < 5 {
			names = append(names, c.Name)
		}
	}
	if len(names) > 0 {
		save()
		startEngine()
	}
	mu.Unlock()
	if len(names) > 0 {
		log.Println("กล้องเปลี่ยน IP:", old, "→", now)
		audit(nil, nil, "moved", strings.Join(names, ", ")+" "+old+" → "+now)
	}
}
