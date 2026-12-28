package main

import (
	"slices";	"bufio";	"crypto/pbkdf2"; "crypto/rand"; "crypto/sha1"; "crypto/sha256"; "crypto/subtle"
	"embed"; "encoding/base64"; "encoding/hex"; "encoding/json"; "errors"; "fmt"; "io"; "io/fs"; "log"
	"net"; "net/http"; "net/http/httputil"; "net/url"; "os"; "os/signal"; "path/filepath"
	"regexp"; "runtime"; "strings"; "sync"; "syscall"; "time"
)

//go:embed web
var web embed.FS

type User struct{ Name, Role, Salt, Hash string; Groups, Cams []string }
type Camera struct{ ID, Name, Group, URL, Onvif, User, Pass string; Rec bool; NVR string; Ch int; CardGB float64; HD string; NoPTZ, Motion bool; MAC string }
type sess struct{ name string; exp time.Time }

var (
	mu       sync.Mutex
	db       DB
	sessions = map[string]sess{}
	fails    = map[string]int{}
	lockT    = map[string]time.Time{}
	dir      string
	hashSlot = make(chan struct{}, 2) // จำกัดการคำนวณรหัสผ่านพร้อมกัน กันยิงล็อกอินรัวจนเครื่องช้า
)

func rnd(n int) string { b := make([]byte, n); rand.Read(b); return hex.EncodeToString(b) }
func hashPw(p, s string) string { k, _ := pbkdf2.Key(sha256.New, p, []byte(s), 600000, 32); return hex.EncodeToString(k) }
func find(name string) *User {
	for i := range db.Users { if db.Users[i].Name == name { return &db.Users[i] } }
	return nil
}
// here คือเปิดจากเบราว์เซอร์บนเครื่องเซิร์ฟเวอร์เอง (ตรวจ Host กัน DNS rebinding)
func here(r *http.Request) bool {
	h, _, err := net.SplitHostPort(r.Host)
	if err != nil { h = r.Host }
	return isLocal(r) && (h == "localhost" || h == "127.0.0.1" || h == "::1")
}

// cookieName แยกชื่อระหว่าง http กับ https เพราะเบราว์เซอร์ไม่ยอมให้ http เขียนทับคุกกี้ที่ https ตั้งไว้
func cookieName(r *http.Request) string { if r.TLS != nil { return "ss" }; return "s" }

// current: เครื่องนี้ดูและคุมได้โดยไม่ล็อกอิน ส่วนสิทธิ์ admin ใช้ได้เฉพาะเครื่องนี้
func current(r *http.Request) *User {
	u := session(r)
	if u != nil && u.Role == "admin" && !here(r) {
		c := *u; c.Role = "operator"; return &c
	}
	if u == nil && here(r) {
		mu.Lock(); defer mu.Unlock()
		if len(db.Users) > 0 { return &User{Role: "operator"} }
	}
	return u
}

func strong(pw, role string) bool {
	if role != "admin" { return len(pw) >= 8 }
	return len(pw) >= 12 && regexp.MustCompile(`\pL`).MatchString(pw) && regexp.MustCompile(`\d`).MatchString(pw)
}

func session(r *http.Request) *User {
	c, err := r.Cookie(cookieName(r))
	if err != nil { return nil }
	mu.Lock(); defer mu.Unlock()
	s, ok := sessions[c.Value]
	if !ok || time.Now().After(s.exp) { return nil }
	x := find(s.name)
	if x == nil { return nil }
	// นับ 30 นาทีจากการใช้งานล่าสุด ไม่ให้หลุดกลางคันขณะกำลังตั้งค่า (การรีเฟรชอัตโนมัติไม่นับ)
	if x.Role == "admin" && r.URL.Path != "/app/state" && r.URL.Path != "/api/ws" { s.exp = time.Now().Add(30 * time.Minute); sessions[c.Value] = s }
	c2 := *x // คืนสำเนา: ถ้าคืนตัวชี้เข้า db แล้วมีการลบผู้ใช้พร้อมกัน จะกลายเป็นสิทธิ์ของคนอื่น
	c2.Groups, c2.Cams = slices.Clone(x.Groups), slices.Clone(x.Cams)
	return &c2
}
func reply(w http.ResponseWriter, v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
func isLocal(r *http.Request) bool { h, _, _ := net.SplitHostPort(r.RemoteAddr); return net.ParseIP(h).IsLoopback() }

func addUser(name, pw, role string) string {
	if name == "" || !strong(pw, role) { return "ต้องมีชื่อ และรหัสอย่างน้อย 8 ตัว (admin: 12 ตัว มีทั้งตัวอักษรและตัวเลข)" }
	if role != "admin" && role != "operator" && role != "viewer" { return "สิทธิ์ไม่ถูกต้อง" }
	if find(name) != nil { return "มีชื่อนี้แล้ว" }
	s := rnd(16)
	db.Users = append(db.Users, User{Name: name, Role: role, Salt: s, Hash: hashPw(pw, s)})
	if save() != nil { db.Users = db.Users[:len(db.Users)-1]; return "บันทึกข้อมูลไม่ได้ (ดิสก์เต็มหรือไม่มีสิทธิ์เขียน)" }
	return ""
}

type req struct{ Action, Name, Password, Role, ID, Dir, IP, Kind, Text string; Recorder Recorder; Num float64; Groups, Cams []string; Pins []Pin; Token string; Camera Camera }

func api(w http.ResponseWriter, r *http.Request) {
	var q req
	if r.Method == "POST" {
		if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&q) != nil {
			http.Error(w, "คำขอไม่ถูกต้อง", 400); return
		}
	}
	u := current(r)
	p := strings.TrimPrefix(r.URL.Path, "/app/")
	switch p {
	case "state":
		var free, total int64; var low bool
		if u != nil && u.Role == "admin" { free, total, low = lowDisk() } // นอก mu: โฟลเดอร์บนเครือข่ายที่หลุดอาจค้างนาน
		mu.Lock(); defer mu.Unlock()
		out := map[string]any{"setup": len(db.Users) == 0, "local": here(r), "version": version}
		if u != nil {
			cams := []map[string]any{}
			for _, c := range db.Cameras { if !canSee(u, c) { continue }; cams = append(cams, map[string]any{"id": c.ID, "name": c.Name, "group": c.Group, "ptz": c.Onvif != "" && !c.NoPTZ, "onvifSet": c.Onvif != "", "online": !down[c.ID], "nvr": c.NVR, "hd": c.HD != "", "last": lastTime(c.ID), "rec": c.Rec, "motion": c.Motion})
				if u.Role == "admin" {
					m := cams[len(cams)-1]
					m["onvif"], m["user"] = c.Onvif, c.User
					if x, err := url.Parse(c.URL); err == nil { m["host"] = x.Hostname() }
				} }
			out["me"], out["role"], out["cameras"] = u.Name, u.Role, cams
			ps := []map[string]any{}
			for _, p := range db.Plans {
				pins := []Pin{}
				for _, pn := range p.Pins { if seesPin(u, pn.Cam) { pins = append(pins, pn) } }
				ps = append(ps, map[string]any{"id": p.ID, "name": p.Name, "pins": pins})
			}
			out["plans"] = ps
			ns := []map[string]string{}
			for _, x := range db.Recorders { if seesPin(u, x.ID) { ns = append(ns, map[string]string{"id": x.ID, "name": x.Name}) } }
			out["nvrs"] = ns
			if u.Name == "" {
				out["me"], out["anon"] = "เครื่องนี้", true
			}
			if here(r) {
				urls := []string{}
				as, _ := net.InterfaceAddrs()
				for _, a := range as { if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() { urls = append(urls, map[bool]string{true: "https://", false: "http://"}[httpsOnly.Load()]+n.IP.String()+":8080") } }
				out["urls"] = urls
			}
			if u.Role == "admin" {
				us := []map[string]any{}
				for _, x := range db.Users { us = append(us, map[string]any{"name": x.Name, "role": x.Role, "groups": x.Groups, "cams": x.Cams}) }
				out["users"], out["feedback"] = us, db.Feedback
				rs := []map[string]any{}
				for _, x := range db.Recorders { rs = append(rs, map[string]any{"id": x.ID, "name": x.Name, "brand": x.Brand, "ip": x.IP, "user": x.User, "channels": x.Channels}) }
				out["recorders"] = rs
				if total > 0 { out["diskFree"], out["diskLow"] = free, low }
				if saveFailed.Load() { out["saveErr"] = true }
				upInfoMu.Lock(); if upInfo.Latest != nil { out["update"] = upInfo.Latest.Version }; upInfoMu.Unlock()
			}
		}
		reply(w, out)
		return
	case "login":
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		hashSlot <- struct{}{}; defer func() { <-hashSlot }()
		mu.Lock()
		if time.Now().Before(lockT[ip]) { mu.Unlock(); http.Error(w, "ลองผิดหลายครั้ง รอ 5 นาที", 429); return }
		if len(db.Users) == 0 {
			if !here(r) { mu.Unlock(); http.Error(w, "ตั้งค่าครั้งแรกต้องทำที่เครื่องเซิร์ฟเวอร์", 403); return }
			if e := addUser(q.Name, q.Password, "admin"); e != "" { mu.Unlock(); http.Error(w, e, 400); return }
		}
		x := &User{Salt: "-"}
		if f := find(q.Name); f != nil { c := *f; x = &c }
		mu.Unlock()
		// คำนวณรหัสนอก mu (ใช้เวลานาน) ไม่งั้นทุกคนค้างระหว่างมีคนล็อกอิน
		ok := subtle.ConstantTimeCompare([]byte(hashPw(q.Password, x.Salt)), []byte(x.Hash)) == 1
		mu.Lock(); defer mu.Unlock()
		if f := find(q.Name); !ok || f == nil || f.Hash != x.Hash {
			if fails[ip]++; fails[ip] >= 5 { lockT[ip] = time.Now().Add(5 * time.Minute); fails[ip] = 0 }
			audit(r, nil, "login-fail", q.Name); http.Error(w, "ชื่อหรือรหัสผ่านไม่ถูกต้อง", 401); return
		}
		delete(fails, ip); audit(r, x, "login", "")
		t := rnd(32)
		sessions[t] = sess{x.Name, time.Now().Add(map[bool]time.Duration{true: 30 * time.Minute, false: 12 * time.Hour}[x.Role == "admin"])}
		http.SetCookie(w, &http.Cookie{Name: cookieName(r), Value: t, Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode})
		reply(w, true)
		return
	}
	if u == nil || r.Method != "POST" && p != "discover" && p != "records" { http.Error(w, "กรุณาเข้าสู่ระบบ", 401); return }
	if p == "logout" {
		if c, err := r.Cookie(cookieName(r)); err == nil { mu.Lock(); delete(sessions, c.Value); mu.Unlock() }
		audit(r, u, "logout", "")
		http.SetCookie(w, &http.Cookie{Name: cookieName(r), Path: "/", MaxAge: -1})
		reply(w, true); return
	}
	if p == "ptz" {
		if u.Role == "viewer" { http.Error(w, "ไม่มีสิทธิ์ควบคุม", 403); return }
		mu.Lock(); var cam Camera
		for _, c := range db.Cameras { if c.ID == q.ID { cam = c } }
		mu.Unlock()
		if !canSee(u, cam) { http.Error(w, "ไม่มีสิทธิ์", 403); return }
		if q.Dir == "reboot" && u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
		if err := ptz(cam, q.Dir); err != nil { http.Error(w, "สั่งกล้องไม่ได้: "+err.Error(), 502); return }
		ptzGuard(cam, q.Dir)
		if q.Dir != "stop" { audit(r, u, "ptz", cam.Name+" "+q.Dir) }
		reply(w, true); return
	}
	if p == "feedback" {
		mu.Lock(); e := addFeedback(u, q); mu.Unlock()
		if e != "" { http.Error(w, e, 400); return }
		reply(w, true); return
	}
	if p == "records" {
		if u.Role == "viewer" { http.Error(w, "ไม่มีสิทธิ์ดูย้อนหลัง", 403); return }
		id := r.URL.Query().Get("id")
		out := []string{}
		if regexp.MustCompile(`^c[0-9a-f]+$`).MatchString(id) && canSee(u, camByID(id)) {
			es, _ := os.ReadDir(filepath.Join(recRoot(), id))
			if r.URL.Query().Get("detail") == "1" {
				l, mv := []clip{}, readMotion(id)
				for _, e := range es { if i, err := e.Info(); err == nil && clipRx.MatchString(e.Name()) { l = append(l, clip{e.Name(), i.Size(), i.ModTime().Unix(), mv[e.Name()][1]}) } }
				reply(w, l); return
			}
			for _, e := range es { out = append(out, e.Name()) }
		}
		reply(w, out); return
	}
	if u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	if p == "discover" { reply(w, discover()); return }
	mu.Lock(); defer mu.Unlock()
	audit(r, u, q.Action, strings.TrimSpace(strings.Join([]string{q.ID, q.Name, q.Camera.Name, q.Recorder.Name, q.Dir}, " ")))
	switch q.Action {
	case "setPins":
		for i := range db.Plans {
			if db.Plans[i].ID != q.ID { continue }
			pins := []Pin{}
			for _, pn := range q.Pins { if pinExists(pn.Cam) && pn.X >= 0 && pn.X <= 1 && pn.Y >= 0 && pn.Y <= 1 && len(pins) < 100 { pins = append(pins, pn) } }
			db.Plans[i].Pins = pins; save()
		}
	case "delPlan":
		for i, p := range db.Plans { if p.ID == q.ID { os.Remove(filepath.Join(dir, "plans", p.File)); db.Plans = append(db.Plans[:i], db.Plans[i+1:]...); save(); break } }
	case "setAccess":
		if x := find(q.Name); x != nil { x.Groups, x.Cams = q.Groups, q.Cams; save() }
	case "addCamera":
		c := q.Camera
		if c.Name == "" || !camURL(c.URL) || (c.HD != "" && !camURL(c.HD)) {
			http.Error(w, "ใส่ชื่อและที่อยู่กล้อง (rtsp:// หรือ http://)", 400); return
		}
		c.ID = "c" + rnd(6)
		db.Cameras = append(db.Cameras, c); save(); startEngine()
		reply(w, map[string]string{"id": c.ID}); return
	case "editCamera":
		for i := range db.Cameras {
			c := &db.Cameras[i]
			if c.ID != q.ID { continue }
			n, old, oldHD := q.Camera, c.URL, c.HD
			nu, err := changeURL(c.URL, q.IP, n.User, q.Password)
			if err != nil || n.Name == "" { http.Error(w, "ข้อมูลไม่ครบ", 400); return }
			if c.HD != "" { if c.HD, err = changeURL(c.HD, q.IP, n.User, q.Password); err != nil { c.HD = "" } }
			if camHost(*c) != camHost(Camera{URL: nu}) { c.MAC = "" } // ผู้ใช้เปลี่ยนไปใช้อีกเครื่อง: ห้ามตามกลับไปหาตัวเดิม
			c.URL = nu
			c.Name, c.Group, c.Onvif, c.NoPTZ = n.Name, n.Group, n.Onvif, n.NoPTZ
			if n.User != "" { c.User = n.User }
			if n.Pass != "" { c.Pass = n.Pass }
			save()
			if c.URL != old || c.HD != oldHD { delete(recFails, c.ID); startEngine() }
			break
		}
	case "addRecorder", "editRecorder", "delRecorder":
		if e := recorderAction(q); e != "" { http.Error(w, e, 400); return }
	case "setCard":
		for i := range db.Cameras { if db.Cameras[i].ID == q.ID && q.Num >= 0 && q.Num < 100000 { db.Cameras[i].CardGB = q.Num; save() } }
	case "fbDone":
		for i := range db.Feedback { if db.Feedback[i].ID == q.ID { db.Feedback[i].Done = !db.Feedback[i].Done; save() } }
	case "fbDel":
		db.Feedback = slices.DeleteFunc(db.Feedback, func(f Feedback) bool { return f.ID == q.ID }); save()
	case "setRec":
		for i := range db.Cameras { if db.Cameras[i].ID == q.ID { db.Cameras[i].Rec = q.Dir != "off"; if q.Dir == "motion" || q.Dir == "always" { db.Cameras[i].Motion = q.Dir == "motion" }; save() } }
	case "delCamera":
		for i, c := range db.Cameras { if c.ID == q.ID { db.Cameras = append(db.Cameras[:i], db.Cameras[i+1:]...); forget(c); save(); startEngine(); break } }
	case "addUser":
		if e := addUser(q.Name, q.Password, q.Role); e != "" { http.Error(w, e, 400); return }
	case "delUser":
		if q.Name == u.Name { http.Error(w, "ลบบัญชีตัวเองไม่ได้", 400); return }
		for i, x := range db.Users { if x.Name == q.Name { db.Users = append(db.Users[:i], db.Users[i+1:]...); save(); break } }
		for k, x := range sessions { if x.name == q.Name { delete(sessions, k) } } // สร้างชื่อเดิมใหม่แล้วของเก่าต้องใช้ไม่ได้
	}
	reply(w, true)
}

// changeURL เปลี่ยน IP / ชื่อผู้ใช้ / รหัส ในที่อยู่สตรีม (ค่าว่าง = ใช้เดิม)
func changeURL(raw, ip, user, pw string) (string, error) {
	x, err := url.Parse(raw)
	if err != nil { return "", err }
	changed := false
	if ip != "" && ip != x.Hostname() {
		if !hostRx.MatchString(ip) { return "", errors.New("IP ไม่ถูกต้อง") }
		if x.Port() != "" { x.Host = net.JoinHostPort(ip, x.Port()) } else { x.Host = ip }
		changed = true
	}
	if x.User != nil || pw != "" {
		p, _ := x.User.Password()
		if pw != "" { p = pw }
		if user == "" { user = x.User.Username() }
		if n := url.UserPassword(user, p); x.User == nil || n.String() != x.User.String() { x.User = n; changed = true }
	}
	if !changed { return raw, nil }
	return x.String(), nil
}

type skewed struct { t time.Time; d time.Duration }
var skewCache sync.Map // ถามเวลากล้องทุกครั้งทำให้ปุ่มหมุน/หยุดตอบช้า จึงจำไว้ 10 นาที

func skewOf(addr string) time.Duration {
	u, err := url.Parse(addr)
	if err != nil { return 0 }
	if v, ok := skewCache.Load(u.Host); ok && time.Since(v.(skewed).t) < 10*time.Minute { return v.(skewed).d }
	d := skew(addr)
	skewCache.Store(u.Host, skewed{time.Now(), d})
	return d
}

var (
	ptzMu     sync.Mutex
	ptzTimers = map[string]*time.Timer{}
	zoomCache sync.Map
)

func ptzKey(c Camera) string { return c.ID + c.Onvif + c.User + c.Pass }

// ptzGuard สั่งหยุดให้เองถ้าไม่มีคำสั่งหยุดตามมา (มือถือหลุด Wi-Fi ขณะกดค้าง กล้องจะหมุนไม่หยุด)
func ptzGuard(c Camera, d string) {
	ptzMu.Lock(); defer ptzMu.Unlock()
	if t := ptzTimers[c.ID]; t != nil { t.Stop(); delete(ptzTimers, c.ID) }
	if slices.Contains([]string{"up", "down", "left", "right", "in", "out"}, d) { ptzTimers[c.ID] = time.AfterFunc(8*time.Second, func() { guard("ptz-stop", func() { ptz(c, "stop") }) }) }
}

// skew คืนค่าเวลากล้องลบเวลาเครื่องนี้ (กล้องปฏิเสธรหัสถ้าเวลาไม่ตรงกัน)
func skew(addr string) time.Duration {
	msg := `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><GetSystemDateAndTime xmlns="http://www.onvif.org/ver10/device/wsdl"/></s:Body></s:Envelope>`
	u, err := url.Parse(addr)
	if err != nil { return 0 }
	res, err := (&http.Client{Timeout: 3 * time.Second}).Post("http://"+u.Host+"/onvif/device_service", "application/soap+xml", strings.NewReader(msg))
	if err != nil { return 0 }
	defer res.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	m := regexp.MustCompile(`(?s)UTCDateTime>(.*?)UTCDateTime>`).FindSubmatch(out)
	if m == nil { return 0 }
	n := func(k string) (v int) {
		if x := regexp.MustCompile(k + `>(\d+)<`).FindSubmatch(m[1]); x != nil { fmt.Sscan(string(x[1]), &v) }
		return
	}
	if n("Year") == 0 { return 0 }
	return time.Until(time.Date(n("Year"), time.Month(n("Month")), n("Day"), n("Hour"), n("Minute"), n("Second"), 0, time.UTC))
}

func soap(c Camera, addr, body string) (string, error) { return soapWith(c, addr, body, "", 5*time.Second) }

func soapWith(c Camera, addr, body, header string, wait time.Duration) (string, error) {
	nonce := []byte(rnd(16)); at := time.Now().Add(skewOf(addr)).UTC().Format(time.RFC3339)
	h := sha1.Sum([]byte(string(nonce) + at + c.Pass))
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(c.User)
	b64 := base64.StdEncoding.EncodeToString
	msg := fmt.Sprintf(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Header><Security xmlns="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd"><UsernameToken><Username>%s</Username><Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">%s</Password><Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">%s</Nonce><Created xmlns="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd">%s</Created></UsernameToken></Security>%s</s:Header><s:Body>%s</s:Body></s:Envelope>`, esc, b64(h[:]), b64(nonce), at, header, body)
	res, err := (&http.Client{Timeout: wait}).Post(addr, "application/soap+xml", strings.NewReader(msg))
	if err != nil { return "", err }
	defer res.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != 200 {
		if x, err := url.Parse(addr); err == nil { skewCache.Delete(x.Host) }
		why := ""
		for _, m := range regexp.MustCompile(`(?:Value|Text|faultstring)[^>]*>([^<]+)<`).FindAllStringSubmatch(string(out), 6) { why += " " + m[1] }
		step := regexp.MustCompile(`^<(\w+)`).FindStringSubmatch(body)
		return "", fmt.Errorf("กล้องตอบ %d ที่ขั้น %s:%s", res.StatusCode, step[1], why)
	}
	return string(out), nil
}

type ptzInfo struct{ media, ptz, tok string }

var ptzCache sync.Map // เก็บข้อมูลกล้องไว้ ไม่ต้องถามใหม่ทุกครั้งที่กด

func ptz(c Camera, d string) (err error) {
	if c.Onvif == "" { return fmt.Errorf("กล้องนี้ไม่ได้ตั้ง ONVIF") }
	base := "http://" + c.Onvif
	if d == "reboot" {
		_, err = soap(c, base+"/onvif/device_service", `<SystemReboot xmlns="http://www.onvif.org/ver10/device/wsdl"/>`)
		return
	}
	i, err := ptzSession(c)
	if err != nil { return err }
	ns := `xmlns="http://www.onvif.org/ver20/ptz/wsdl"`
	zv, isZoom := map[string]float64{"in": .5, "out": -.5}[d]
	if isZoom {
		z, ok := zoomCache.Load(ptzKey(c))
		if !ok {
			nodes, err := soap(c, i.ptz, `<GetNodes xmlns="http://www.onvif.org/ver20/ptz/wsdl"/>`)
			if err != nil { return err }
			z = strings.Contains(nodes, "ContinuousZoomVelocitySpace")
			zoomCache.Store(ptzKey(c), z)
		}
		if !z.(bool) { return fmt.Errorf("กล้องตัวนี้ซูมไม่ได้") }
	}
	body := fmt.Sprintf(`<Stop %s><ProfileToken>%s</ProfileToken></Stop>`, ns, i.tok)
	if s, ok := map[string][2]float64{"up": {0, .5}, "down": {0, -.5}, "left": {-.5, 0}, "right": {.5, 0}}[d]; ok {
		body = fmt.Sprintf(`<ContinuousMove %s><ProfileToken>%s</ProfileToken><Velocity><PanTilt xmlns="http://www.onvif.org/ver10/schema" x="%g" y="%g"/></Velocity></ContinuousMove>`, ns, i.tok, s[0], s[1])
	}
	if isZoom {
		body = fmt.Sprintf(`<ContinuousMove %s><ProfileToken>%s</ProfileToken><Velocity><Zoom xmlns="http://www.onvif.org/ver10/schema" x="%g"/></Velocity></ContinuousMove>`, ns, i.tok, zv)
	}
	if _, err = soap(c, i.ptz, body); err != nil { ptzCache.Delete(ptzKey(c)) }
	return
}

func discover() []string {
	found := []string{}
	ifs, _ := net.InterfaceAddrs()
	seen := map[string]bool{}
	for _, a := range ifs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() == nil || n.IP.IsLoopback() { continue }
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: n.IP})
		if err != nil { continue }
		conn.WriteToUDP([]byte(`<e:Envelope xmlns:e="http://www.w3.org/2003/05/soap-envelope" xmlns:w="http://schemas.xmlsoap.org/ws/2004/08/addressing" xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery"><e:Header><w:MessageID>uuid:`+rnd(16)+`</w:MessageID><w:To>urn:schemas-xmlsoap-org:ws:2005:04:discovery</w:To><w:Action>http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</w:Action></e:Header><e:Body><d:Probe/></e:Body></e:Envelope>`), &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 3702})
		conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		buf := make([]byte, 16384)
		for {
			k, from, err := conn.ReadFromUDP(buf)
			if err != nil { break }
			if ip := from.IP.String(); strings.Contains(string(buf[:k]), "onvif") && !seen[ip] { seen[ip] = true; found = append(found, ip) }
		}
		conn.Close()
	}
	return found
}

// resetAdmin ตั้งรหัสใหม่ให้ผู้ดูแล ใช้ได้เฉพาะคนที่นั่งหน้าเครื่องเซิร์ฟเวอร์
func resetAdmin() {
	in := bufio.NewScanner(os.Stdin)
	ask := func(q string) string { fmt.Print(q); in.Scan(); return strings.TrimRight(in.Text(), "\r\n") }
	fmt.Println("บัญชีผู้ดูแลที่มี:")
	for _, u := range db.Users { if u.Role == "admin" { fmt.Println("  -", u.Name) } }
	u := find(ask("พิมพ์ชื่อบัญชี: "))
	if u == nil || u.Role != "admin" { fmt.Println("ไม่พบบัญชีผู้ดูแลนี้"); return }
	pw := ask("รหัสใหม่ (12 ตัวขึ้นไป มีตัวอักษรและตัวเลข): ")
	if !strong(pw, "admin") { fmt.Println("ต้องยาว 12 ตัวขึ้นไป มีทั้งตัวอักษรและตัวเลข"); return }
	u.Salt = rnd(16); u.Hash = hashPw(pw, u.Salt)
	if err := save(); err != nil { fmt.Println("บันทึกไม่ได้:", err); return }
	fmt.Println("เปลี่ยนรหัสแล้ว เปิด camview.exe ได้ตามปกติ")
}

// version: 1.0 = เพิ่มกล้องและหมุนกล้องได้ รุ่นถัดไปนับตามชุดฟีเจอร์ (ดูประวัติใน README)
const version = "2.4.0"

// logTo เก็บบันทึกการทำงานใน camview.log (รุ่นติดตั้งไม่มีหน้าต่างให้ดู) เกิน 2 MB ขึ้นไฟล์ใหม่ตอนเปิดโปรแกรม
func logTo() {
	p := filepath.Join(dir, "camview.log")
	if s, err := os.Stat(p); err == nil && s.Size() > 2<<20 { os.Rename(p, p+".1") }
	if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600); err == nil { log.SetOutput(io.MultiWriter(f, os.Stderr)) }
}

// tell ขึ้นหน้าต่างข้อความ ยกเว้นตอนเปิดก่อนล็อกอิน (-boot) ซึ่งไม่มีจอให้กดปิด โปรแกรมจะค้าง
func tell(m string) { if !slices.Contains(os.Args, "-boot") { alertBox(m) } }

func fatal(v ...any) { m := fmt.Sprint(v...); log.Println(m); tell(m); os.Exit(1) }

// server ห่อทุกคำขอ: กันหน้าเว็บอื่นฝังหน้านี้ และไม่ให้เบราว์เซอร์ใช้หน้าเก่าหลังอัปเดต
func server(h http.Handler) *http.Server {
	return &http.Server{ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute, ErrorLog: log.New(io.Discard, "", 0), Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			e := recover()
			if e == http.ErrAbortHandler { panic(e) }
			if e != nil { log.Printf("คำขอ %s ผิดพลาด: %v", r.URL.Path, e); http.Error(w, "เกิดข้อผิดพลาดในโปรแกรม ลองใหม่อีกครั้ง", 500) }
		}()
		w.Header().Set("X-Frame-Options", "DENY"); w.Header().Set("X-Content-Type-Options", "nosniff"); w.Header().Set("Referrer-Policy", "no-referrer")
		if secureOnly(w, r) { return }
		h.ServeHTTP(w, r)
	})}
}

func routes() http.Handler {
	target, _ := url.Parse("http://127.0.0.1:1984")
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) { http.Error(w, "ตัวส่งภาพยังไม่พร้อม", 502) }
	site, _ := fs.Sub(web, "web")
	static := http.FileServerFS(site)
	mux := http.NewServeMux()
	mux.HandleFunc("/app/", api)
	mux.HandleFunc("/api/ws", func(w http.ResponseWriter, r *http.Request) {
		u := current(r)
		if u == nil { http.Error(w, "unauthorized", 401); return }
		if o := r.Header.Get("Origin"); o != "" { if x, err := url.Parse(o); err != nil || x.Host != r.Host { http.Error(w, "forbidden", 403); return } }
		id := r.URL.Query().Get("src")
		cam := camByID(strings.TrimSuffix(id, "_hd"))
		if strings.HasPrefix(id, "p") {
			if cam = takePlayback(id, u); cam.ID != "" { defer endPlayback(id) }
		} else if id != cam.ID && cam.HD == "" { cam = Camera{} }
		if cam.ID == "" { http.NotFound(w, r); return }
		if !canSee(u, cam) { http.Error(w, "forbidden", 403); return }
		if id[0] != 'p' { auditOnce(r, u, "view", cam.Name) }
		waitEngine(r, id)
		viewers.Add(1); defer viewers.Add(-1)
		r.URL.RawQuery = "src=" + id
		proxy.ServeHTTP(w, r)
	})
	js := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { waitEngine(r, ""); r.URL.RawQuery = ""; proxy.ServeHTTP(w, r) })
	for _, f := range []string{"/video-stream.js", "/video-rtc.js"} { mux.Handle("GET "+f, js) }
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Cache-Control", "no-cache"); static.ServeHTTP(w, r) })
	mux.HandleFunc("/rec/", func(w http.ResponseWriter, r *http.Request) {
		u := current(r)
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/rec/"), "/")
		if u == nil || u.Role == "viewer" || !strings.HasSuffix(r.URL.Path, ".mp4") || len(parts) != 2 || !canSee(u, camByID(parts[0])) { http.Error(w, "ไม่มีสิทธิ์", 403); return }
		usedAt.Store(time.Now().Unix())
		auditOnce(r, u, "playback", camByID(parts[0]).Name+" "+parts[1])
		http.StripPrefix("/rec/", http.FileServer(http.Dir(recRoot()))).ServeHTTP(w, r)
	})
	for p, h := range map[string]http.HandlerFunc{
		"/app/settings": settingsH, "/app/outages": outagesH, "/app/probe": probe, "/app/presets": presetsH, "/app/hd": hdH,
		"/app/planupload": planUpload, "/plan/": planImage, "/app/audit": auditList, "/app/backups": backups, "/app/export": export,
		"/app/import": restore, "/app/snap": snap, "/app/info": info, "/app/sd": sdAll, "/app/streams": streams, "/app/fleet": fleetAll, "/app/health": healthH,
		"/app/baseline": saveBaseline, "/last/": serveLast, "/app/feedback.csv": feedbackCSV, "/app/storage": storage, "/app/update": updateH, "/app/detect": detectH, "/app/quit": quitH, "/app/nvr": nvrH, "/app/motion": motionH, "/app/clip": clipH, "/app/boot": bootH, "/app/ca.crt": caFile, "/app/nvrplay": nvrPlayH,
	} { mux.HandleFunc(p, h) }
	return mux
}

var (
	srv      *http.Server
	stopOnce sync.Once
)

// stopAll ปิดเว็บ การบันทึก และตัวส่งภาพให้เรียบร้อย (ไฟล์วิดีโอไม่ค้าง)
func stopAll() { stopOnce.Do(func() { srv.Close(); stopRecords(); stopEngine() }) }

// quitH ปิดโปรแกรมทั้งหมดจากหน้าเว็บ (การปิดหน้าต่างปิดแค่หน้าจอ โปรแกรมยังบันทึกอยู่เบื้องหลัง)
func quitH(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	if !upMu.TryLock() { http.Error(w, "กำลังอัปเดตอยู่", 409); return } // ไม่ปลดล็อก: ห้ามเริ่มอัปเดตขณะกำลังปิด
	audit(r, u, "quit", "")
	log.Println("ปิดโปรแกรมจากหน้าตั้งค่า")
	reply(w, true)
	go func() { time.Sleep(500 * time.Millisecond); stopAll(); os.Exit(0) }() // ให้หน้าเว็บได้รับคำตอบก่อน
}

func main() {
	arg := func(a string) bool { return slices.Contains(os.Args[1:], a) }
	if arg("-version") { fmt.Println(version); return }
	for _, a := range os.Args[1:] { if s, ok := strings.CutPrefix(a, "-boot-on="); ok { os.Exit(bootCommand(s)) } }
	bg := arg("-background") // เปิดอัตโนมัติตอนเปิดเครื่อง: ไม่เด้งหน้าต่าง
	exe, _ := os.Executable(); dir = filepath.Dir(exe)
	if d := os.Getenv("CAMVIEW_DIR"); d != "" { dir = d } // สำหรับพัฒนา: ใช้โฟลเดอร์ข้อมูลที่กำหนดแทนโฟลเดอร์ของ exe
	if d, err := filepath.Abs(dir); err == nil { dir = d }
	reset := arg("-reset")
	if reset { attachConsole() }
	logTo()
	ln, err := net.Listen("tcp", ":8080")
	for i := 0; err != nil && arg("-wait") && i < 40; i++ { time.Sleep(500 * time.Millisecond); ln, err = net.Listen("tcp", ":8080") } // เพิ่งอัปเดต: รอรุ่นเดิมปล่อยพอร์ต
	if err != nil && !reset && runtime.GOOS == "windows" && runningVersion(&http.Client{Timeout: 5 * time.Second}) != "" {
		// เปิดซ้ำขณะโปรแกรมทำงานอยู่: แค่เปิดหน้าเว็บ
		if !bg { openUI() }
		return
	}
	if err != nil { fatal("เปิดไม่ได้ พอร์ต 8080 ถูกใช้อยู่ กรุณาปิดโปรแกรมที่เปิดค้างอยู่ก่อน: ", err) }
	// อ่านข้อมูลหลังจองพอร์ตได้แล้วเท่านั้น กันสองโปรแกรมเขียน data.json ทับกัน
	if err := loadDB(); err != nil { fatal(err) }
	if reset { resetAdmin(); return }
	applySettings()
	os.MkdirAll(recRoot(), 0700)
	startEngine()
	srv = server(routes())
	go engineLoop()
	watch()
	autoUpdate()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { <-sig; stopAll(); os.Exit(0) }()
	log.Println("camview v"+version+" เปิดใช้งานที่ http://localhost:8080")
	for _, a := range func() []net.Addr { a, _ := net.InterfaceAddrs(); return a }() {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() { log.Println("จากมือถือ (Wi-Fi เดียวกัน): http://" + n.IP.String() + ":8080") }
	}
	if runtime.GOOS == "windows" && !bg { openUI() }
	if err := srv.Serve(bothOn(ln)); err != http.ErrServerClosed { fatal("เซิร์ฟเวอร์หยุดทำงาน: ", err) }
	select {} // stopAll กำลังปิดหรืออัปเดตอยู่ ผู้เรียกเป็นคนจบโปรแกรม
}
