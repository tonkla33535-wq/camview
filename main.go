package main

import (
	"slices";	"bufio";	"crypto/pbkdf2"; "crypto/rand"; "crypto/sha1"; "crypto/sha256"; "crypto/subtle"
	"embed"; "encoding/base64"; "encoding/hex"; "encoding/json"; "fmt"; "io"; "io/fs"; "log"
	"net"; "net/http"; "net/http/httputil"; "net/url"; "os"; "os/exec"; "path/filepath"
	"regexp"; "runtime"; "strings"; "sync"; "time"
)

//go:embed web
var web embed.FS

type User struct{ Name, Role, Salt, Hash string; Groups, Cams []string }
type Camera struct{ ID, Name, Group, URL, Onvif, User, Pass string; Rec bool; NVR string; Ch int; CardGB float64; HD string }
type sess struct{ name string; exp time.Time }

var (
	mu       sync.Mutex
	db       struct{ Users []User; Cameras []Camera; Feedback []Feedback; Recorders []Recorder; Baseline []Fleet; BaselineAt string; Settings Settings; Outages []Outage; Plans []Plan }
	sessions = map[string]sess{}
	fails    = map[string]int{}
	lockT    = map[string]time.Time{}
	dir      string
	engine   *exec.Cmd
)

func rnd(n int) string { b := make([]byte, n); rand.Read(b); return hex.EncodeToString(b) }
func hashPw(p, s string) string { k, _ := pbkdf2.Key(sha256.New, p, []byte(s), 600000, 32); return hex.EncodeToString(k) }
func save() error { b, _ := json.Marshal(db); return os.WriteFile(filepath.Join(dir, "data.json"), b, 0600) }

func startEngine() {
	if engine != nil && engine.Process != nil { engine.Process.Kill(); engine.Wait() }
	s := map[string]string{}
	for _, c := range db.Cameras { s[c.ID] = c.URL; if c.HD != "" { s[c.ID+"_hd"] = c.HD } }
	b, _ := json.Marshal(map[string]any{"api": map[string]string{"listen": "127.0.0.1:1984"},
		"rtsp": map[string]string{"listen": "127.0.0.1:8554"}, "webrtc": map[string]string{"listen": ":8555"}, "streams": s})
	cfg := filepath.Join(dir, "go2rtc.yaml")
	os.WriteFile(cfg, b, 0600)
	name := "go2rtc"
	if runtime.GOOS == "windows" { name += ".exe" }
	engine = exec.Command(filepath.Join(dir, name), "-config", cfg)
	if err := engine.Start(); err != nil { log.Println("เปิด go2rtc ไม่ได้:", err) }
}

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
	c, err := r.Cookie("s")
	if err != nil { return nil }
	mu.Lock(); defer mu.Unlock()
	s, ok := sessions[c.Value]
	if !ok || time.Now().After(s.exp) { return nil }
	return find(s.name)
}
func reply(w http.ResponseWriter, v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
func isLocal(r *http.Request) bool { h, _, _ := net.SplitHostPort(r.RemoteAddr); return net.ParseIP(h).IsLoopback() }

func addUser(name, pw, role string) string {
	if name == "" || !strong(pw, role) { return "ต้องมีชื่อ และรหัสอย่างน้อย 8 ตัว (admin: 12 ตัว มีทั้งตัวอักษรและตัวเลข)" }
	if role != "admin" && role != "operator" && role != "viewer" { return "สิทธิ์ไม่ถูกต้อง" }
	if find(name) != nil { return "มีชื่อนี้แล้ว" }
	s := rnd(16)
	db.Users = append(db.Users, User{Name: name, Role: role, Salt: s, Hash: hashPw(pw, s)})
	save()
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
		mu.Lock(); defer mu.Unlock()
		out := map[string]any{"setup": len(db.Users) == 0, "local": isLocal(r), "version": version}
		if u != nil {
			cams := []map[string]any{}
			for _, c := range db.Cameras { if !canSee(u, c) { continue }; cams = append(cams, map[string]any{"id": c.ID, "name": c.Name, "group": c.Group, "ptz": c.Onvif != "", "online": !down[c.ID], "nvr": c.NVR, "hd": c.HD != "", "last": lastTime(c.ID), "rec": c.Rec})
				if u.Role == "admin" {
					m := cams[len(cams)-1]
					m["onvif"], m["user"] = c.Onvif, c.User
					if x, err := url.Parse(c.URL); err == nil { m["host"] = x.Hostname() }
				} }
			out["me"], out["role"], out["cameras"] = u.Name, u.Role, cams
			ps := []map[string]any{}
			for _, p := range db.Plans {
				pins := []Pin{}
				for _, pn := range p.Pins { if canSee(u, findCam(pn.Cam)) { pins = append(pins, pn) } }
				ps = append(ps, map[string]any{"id": p.ID, "name": p.Name, "pins": pins})
			}
			out["plans"] = ps
			if u.Name == "" {
				out["me"], out["anon"] = "เครื่องนี้", true
			}
			if here(r) {
				urls := []string{}
				as, _ := net.InterfaceAddrs()
				for _, a := range as { if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() { urls = append(urls, "http://"+n.IP.String()+":8080") } }
				out["urls"] = urls
			}
			if u.Role == "admin" {
				us := []map[string]any{}
				for _, x := range db.Users { us = append(us, map[string]any{"name": x.Name, "role": x.Role, "groups": x.Groups, "cams": x.Cams}) }
				out["users"], out["feedback"] = us, db.Feedback
				rs := []map[string]any{}
				for _, x := range db.Recorders { rs = append(rs, map[string]any{"id": x.ID, "name": x.Name, "brand": x.Brand, "ip": x.IP, "user": x.User, "channels": x.Channels}) }
				out["recorders"] = rs
				if free, total, low := lowDisk(); total > 0 { out["diskFree"], out["diskLow"] = free, low }
			}
		}
		reply(w, out)
		return
	case "login":
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		mu.Lock(); defer mu.Unlock()
		if time.Now().Before(lockT[ip]) { http.Error(w, "ลองผิดหลายครั้ง รอ 5 นาที", 429); return }
		if len(db.Users) == 0 {
			if !isLocal(r) { http.Error(w, "ตั้งค่าครั้งแรกต้องทำที่เครื่องเซิร์ฟเวอร์", 403); return }
			if e := addUser(q.Name, q.Password, "admin"); e != "" { http.Error(w, e, 400); return }
		}
		x := find(q.Name)
		if x == nil || subtle.ConstantTimeCompare([]byte(hashPw(q.Password, x.Salt)), []byte(x.Hash)) != 1 {
			if fails[ip]++; fails[ip] >= 5 { lockT[ip] = time.Now().Add(5 * time.Minute); fails[ip] = 0 }
			audit(r, nil, "login-fail", q.Name); http.Error(w, "ชื่อหรือรหัสผ่านไม่ถูกต้อง", 401); return
		}
		delete(fails, ip); audit(r, x, "login", "")
		t := rnd(32)
		sessions[t] = sess{x.Name, time.Now().Add(map[bool]time.Duration{true: 30 * time.Minute, false: 12 * time.Hour}[x.Role == "admin"])}
		http.SetCookie(w, &http.Cookie{Name: "s", Value: t, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		reply(w, true)
		return
	}
	if u == nil || r.Method != "POST" && p != "discover" && p != "records" { http.Error(w, "กรุณาเข้าสู่ระบบ", 401); return }
	if p == "logout" {
		if c, err := r.Cookie("s"); err == nil { mu.Lock(); delete(sessions, c.Value); mu.Unlock() }
		audit(r, u, "logout", "")
		http.SetCookie(w, &http.Cookie{Name: "s", Path: "/", MaxAge: -1})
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
			for _, pn := range q.Pins { if findCam(pn.Cam).ID != "" && pn.X >= 0 && pn.X <= 1 && pn.Y >= 0 && pn.Y <= 1 && len(pins) < 100 { pins = append(pins, pn) } }
			db.Plans[i].Pins = pins; save()
		}
	case "delPlan":
		for i, p := range db.Plans { if p.ID == q.ID { os.Remove(filepath.Join(dir, "plans", p.File)); db.Plans = append(db.Plans[:i], db.Plans[i+1:]...); save(); break } }
	case "setAccess":
		if x := find(q.Name); x != nil { x.Groups, x.Cams = q.Groups, q.Cams; save() }
	case "addCamera":
		c := q.Camera
		x, err := url.Parse(c.URL)
		if err != nil || x.Host == "" || !strings.Contains(" rtsp rtsps http https ", " "+x.Scheme+" ") || c.Name == "" {
			http.Error(w, "ใส่ชื่อและที่อยู่กล้อง (rtsp:// หรือ http://)", 400); return
		}
		c.ID = "c" + rnd(6)
		db.Cameras = append(db.Cameras, c); save(); startEngine()
	case "editCamera":
		for i := range db.Cameras {
			c := &db.Cameras[i]
			if c.ID != q.ID { continue }
			n, old := q.Camera, c.URL
			x, err := url.Parse(c.URL)
			if err != nil || n.Name == "" { http.Error(w, "ข้อมูลไม่ครบ", 400); return }
			changed := false
			if q.IP != "" && q.IP != x.Hostname() {
				if x.Port() != "" { x.Host = net.JoinHostPort(q.IP, x.Port()) } else { x.Host = q.IP }
				changed = true
			}
			if x.User != nil || q.Password != "" {
				pw, _ := x.User.Password()
				if q.Password != "" { pw = q.Password }
				name := x.User.Username()
				if n.User != "" { name = n.User }
				if old := url.UserPassword(name, pw); x.User == nil || old.String() != x.User.String() { x.User = old; changed = true }
			}
			if changed { c.URL = x.String() }
			c.Name, c.Group, c.Onvif = n.Name, n.Group, n.Onvif
			if n.User != "" { c.User = n.User }
			if n.Pass != "" { c.Pass = n.Pass }
			save()
			if c.URL != old { startEngine() }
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
		for i := range db.Cameras { if db.Cameras[i].ID == q.ID { db.Cameras[i].Rec = q.Dir == "on"; save() } }
	case "delCamera":
		for i, c := range db.Cameras { if c.ID == q.ID { db.Cameras = append(db.Cameras[:i], db.Cameras[i+1:]...); save(); startEngine(); break } }
	case "addUser":
		if e := addUser(q.Name, q.Password, q.Role); e != "" { http.Error(w, e, 400); return }
	case "delUser":
		if q.Name == u.Name { http.Error(w, "ลบบัญชีตัวเองไม่ได้", 400); return }
		for i, x := range db.Users { if x.Name == q.Name { db.Users = append(db.Users[:i], db.Users[i+1:]...); save(); break } }
	}
	reply(w, true)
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

func soap(c Camera, addr, body string) (string, error) {
	nonce := []byte(rnd(16)); at := time.Now().Add(skew(addr)).UTC().Format(time.RFC3339)
	h := sha1.Sum([]byte(string(nonce) + at + c.Pass))
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(c.User)
	b64 := base64.StdEncoding.EncodeToString
	msg := fmt.Sprintf(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Header><Security xmlns="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd"><UsernameToken><Username>%s</Username><Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">%s</Password><Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">%s</Nonce><Created xmlns="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd">%s</Created></UsernameToken></Security></s:Header><s:Body>%s</s:Body></s:Envelope>`, esc, b64(h[:]), b64(nonce), at, body)
	res, err := (&http.Client{Timeout: 5 * time.Second}).Post(addr, "application/soap+xml", strings.NewReader(msg))
	if err != nil { return "", err }
	defer res.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != 200 {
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
	key := c.ID + c.Onvif + c.User + c.Pass
	v, ok := ptzCache.Load(key)
	if !ok {
		caps, err := soap(c, base+"/onvif/device_service", `<GetCapabilities xmlns="http://www.onvif.org/ver10/device/wsdl"><Category>All</Category></GetCapabilities>`)
		if err != nil { return err }
		addr := func(k string) string {
			m := regexp.MustCompile(`(?s)<(?:\w+:)?` + k + `>.*?XAddr>([^<]+)<`).FindStringSubmatch(caps)
			if m == nil { return "" }
			x, err := url.Parse(m[1]); if err != nil { return "" }
			return base + x.Path
		}
		i := ptzInfo{media: addr("Media"), ptz: addr("PTZ")}
		if i.media == "" || i.ptz == "" { return fmt.Errorf("กล้องไม่รองรับ PTZ") }
		prof, err := soap(c, i.media, `<GetProfiles xmlns="http://www.onvif.org/ver10/media/wsdl"/>`)
		if err != nil { return err }
		m := regexp.MustCompile(`Profiles[^>]*?token="([^"<>&]+)"`).FindStringSubmatch(prof)
		if m == nil { return fmt.Errorf("ไม่พบโปรไฟล์") }
		i.tok = m[1]
		v = i
		ptzCache.Store(key, v)
	}
	i := v.(ptzInfo)
	ns := `xmlns="http://www.onvif.org/ver20/ptz/wsdl"`
	zv, isZoom := map[string]float64{"in": .5, "out": -.5}[d]
	if isZoom {
		nodes, err := soap(c, i.ptz, `<GetNodes xmlns="http://www.onvif.org/ver20/ptz/wsdl"/>`)
		if err != nil { return err }
		if !strings.Contains(nodes, "ContinuousZoomVelocitySpace") { return fmt.Errorf("กล้องตัวนี้ซูมไม่ได้") }
	}
	body := fmt.Sprintf(`<Stop %s><ProfileToken>%s</ProfileToken></Stop>`, ns, i.tok)
	if s, ok := map[string][2]float64{"up": {0, .5}, "down": {0, -.5}, "left": {-.5, 0}, "right": {.5, 0}}[d]; ok {
		body = fmt.Sprintf(`<ContinuousMove %s><ProfileToken>%s</ProfileToken><Velocity><PanTilt xmlns="http://www.onvif.org/ver10/schema" x="%g" y="%g"/></Velocity></ContinuousMove>`, ns, i.tok, s[0], s[1])
	}
	if isZoom {
		body = fmt.Sprintf(`<ContinuousMove %s><ProfileToken>%s</ProfileToken><Velocity><Zoom xmlns="http://www.onvif.org/ver10/schema" x="%g"/></Velocity></ContinuousMove>`, ns, i.tok, zv)
	}
	if _, err = soap(c, i.ptz, body); err != nil { ptzCache.Delete(key) }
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
const version = "1.9.1"

func main() {
	bg := len(os.Args) > 1 && os.Args[1] == "-background" // เปิดอัตโนมัติตอนเปิดเครื่อง: ไม่เด้งหน้าต่าง
	exe, _ := os.Executable(); dir = filepath.Dir(exe)
	if d := os.Getenv("CAMVIEW_DIR"); d != "" { dir = d } // สำหรับพัฒนา: ใช้โฟลเดอร์ข้อมูลที่กำหนดแทนโฟลเดอร์ของ exe
	if b, err := os.ReadFile(filepath.Join(dir, "data.json")); err == nil {
		if err := json.Unmarshal(b, &db); err != nil { log.Fatal("data.json เสียหาย: ", err) }
	}
	applySettings()
	ln, err := net.Listen("tcp", ":8080")
	if err != nil && (len(os.Args) == 1 || bg) && runtime.GOOS == "windows" {
		// เปิดซ้ำขณะโปรแกรมทำงานอยู่: แค่เปิดหน้าเว็บ
		if !bg { openUI() }
		return
	}
	if err != nil { log.Fatal("เปิดไม่ได้ กรุณาปิดโปรแกรมที่เปิดค้างอยู่ก่อน: ", err) }
	if len(os.Args) > 1 && os.Args[1] == "-reset" { resetAdmin(); return }
	startEngine()
	target, _ := url.Parse("http://127.0.0.1:1984")
	proxy := httputil.NewSingleHostReverseProxy(target)
	site, _ := fs.Sub(web, "web")
	static := http.FileServerFS(site)
	mux := http.NewServeMux()
	mux.HandleFunc("/app/", api)
	mux.HandleFunc("/api/ws", func(w http.ResponseWriter, r *http.Request) {
		if current(r) == nil { http.Error(w, "unauthorized", 401); return }
		id, ok := r.URL.Query().Get("src"), false
		mu.Lock(); for _, c := range db.Cameras { ok = ok || c.ID == id || (c.HD != "" && c.ID+"_hd" == id) }; mu.Unlock()
		if !ok { http.NotFound(w, r); return }
		if cam, u := camByID(strings.TrimSuffix(id, "_hd")), current(r); !canSee(u, cam) { http.Error(w, "forbidden", 403); return } else { auditOnce(r, u, "view", cam.Name) }
		r.URL.RawQuery = "src=" + id
		proxy.ServeHTTP(w, r)
	})
	for _, f := range []string{"/video-stream.js", "/video-rtc.js"} { mux.Handle("GET "+f, proxy) }
	mux.Handle("/", static)
	mux.HandleFunc("/rec/", func(w http.ResponseWriter, r *http.Request) {
		u := current(r)
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/rec/"), "/")
		if u == nil || u.Role == "viewer" || !strings.HasSuffix(r.URL.Path, ".mp4") || len(parts) != 2 || !canSee(u, camByID(parts[0])) { http.Error(w, "ไม่มีสิทธิ์", 403); return }
		auditOnce(r, u, "playback", camByID(parts[0]).Name+" "+parts[1])
		http.StripPrefix("/rec/", http.FileServer(http.Dir(recRoot()))).ServeHTTP(w, r)
	})
	mux.HandleFunc("/app/settings", settingsH)
	mux.HandleFunc("/app/outages", outagesH)
	mux.HandleFunc("/app/probe", probe)
	mux.HandleFunc("/app/presets", presetsH)
	mux.HandleFunc("/app/hd", hdH)
	mux.HandleFunc("/app/planupload", planUpload)
	mux.HandleFunc("/plan/", planImage)
	mux.HandleFunc("/app/audit", auditList)
	mux.HandleFunc("/app/backups", backups)
	mux.HandleFunc("/app/export", export)
	mux.HandleFunc("/app/import", restore)
	mux.HandleFunc("/app/snap", snap)
	mux.HandleFunc("/app/info", info)
	mux.HandleFunc("/app/sd", sdAll)
	mux.HandleFunc("/app/streams", streams)
	mux.HandleFunc("/app/fleet", fleetAll)
	mux.HandleFunc("/app/baseline", saveBaseline)
	mux.HandleFunc("/last/", serveLast)
	mux.HandleFunc("/app/feedback.csv", feedbackCSV)
	mux.HandleFunc("/app/storage", storage)
	go watch()
	log.Println("camview v"+version+" เปิดใช้งานที่ http://localhost:8080")
	for _, a := range func() []net.Addr { a, _ := net.InterfaceAddrs(); return a }() {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() { log.Println("จากมือถือ (Wi-Fi เดียวกัน): http://" + n.IP.String() + ":8080") }
	}
	if runtime.GOOS == "windows" && !bg { openUI() }
	log.Fatal(http.Serve(ln, mux))
}
