package main

import (
	"encoding/json"; "fmt"; "html"; "io"; "net"; "net/http"; "net/url"; "regexp"; "strconv"
)

type streamItem struct {
	Name, Info, URL, Enc string
	W, H                 int
}

// fetchStreams อ่านรายการสตรีมจากกล้องผ่าน ONVIF แล้วใส่ IP ที่เชื่อมต่อจริงและรหัสให้เอง
func fetchStreams(c Camera) ([]streamItem, error) {
	host, _, err := net.SplitHostPort(c.Onvif)
	if err != nil || host == "" { return nil, fmt.Errorf("ใส่ IP กล้อง") }
	base := "http://" + c.Onvif
	caps, err := soap(c, base+"/onvif/device_service", `<GetCapabilities xmlns="http://www.onvif.org/ver10/device/wsdl"><Category>Media</Category></GetCapabilities>`)
	if err != nil { return nil, fmt.Errorf("อ่านไม่ได้: %v", err) }
	m := regexp.MustCompile(`(?s)Media>.*?XAddr>([^<]+)<`).FindStringSubmatch(caps)
	if m == nil { return nil, fmt.Errorf("กล้องไม่ตอบข้อมูลสตรีม") }
	mx, err := url.Parse(html.UnescapeString(m[1]))
	if err != nil { return nil, fmt.Errorf("กล้องไม่ตอบข้อมูลสตรีม") }
	media := base + mx.Path
	prof, err := soap(c, media, `<GetProfiles xmlns="http://www.onvif.org/ver10/media/wsdl"/>`)
	if err != nil { return nil, fmt.Errorf("อ่านไม่ได้: %v", err) }
	out := []streamItem{}
	for _, p := range regexp.MustCompile(`(?s)<(?:\w+:)?Profiles\b([^>]*)>(.*?)</(?:\w+:)?Profiles>`).FindAllStringSubmatch(prof, 6) {
		tok := regexp.MustCompile(`token="([^"]+)"`).FindStringSubmatch(p[1])
		if tok == nil { continue }
		body := `<GetStreamUri xmlns="http://www.onvif.org/ver10/media/wsdl"><StreamSetup><Stream xmlns="http://www.onvif.org/ver10/schema">RTP-Unicast</Stream><Transport xmlns="http://www.onvif.org/ver10/schema"><Protocol>RTSP</Protocol></Transport></StreamSetup><ProfileToken>` + html.EscapeString(tok[1]) + `</ProfileToken></GetStreamUri>`
		res, err := soap(c, media, body)
		if err != nil { continue }
		x, err := url.Parse(html.UnescapeString(tagOf(res, "Uri")))
		if err != nil || x.Scheme != "rtsp" { continue }
		if x.Port() != "" { x.Host = net.JoinHostPort(host, x.Port()) } else { x.Host = host }
		x.User = url.UserPassword(c.User, c.Pass)
		w, _ := strconv.Atoi(tagOf(p[2], "Width")); h, _ := strconv.Atoi(tagOf(p[2], "Height"))
		enc := tagOf(p[2], "Encoding")
		info := fmt.Sprintf("%dx%d %s", w, h, enc)
		if enc == "H265" { info += " ⚠H265" }
		name := tagOf(p[2], "Name")
		if name == "" { name = tok[1] }
		out = append(out, streamItem{name, info, x.String(), enc, w, h})
	}
	return out, nil
}

func streams(w http.ResponseWriter, r *http.Request) {
	var q req
	if u := current(r); r.Method != "POST" || u == nil || u.Role != "admin" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&q) != nil { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	l, err := fetchStreams(q.Camera)
	if err != nil {
		code := 502
		if err.Error() == "ใส่ IP กล้อง" { code = 400 }
		http.Error(w, err.Error(), code); return
	}
	reply(w, l)
}

// hdH ตั้งสตรีมหลักความละเอียดสูงสุด (H264) ให้กล้องที่เลือก ใช้สลับเป็นภาพ HD (เฉพาะผู้ดูแล)
func hdH(w http.ResponseWriter, r *http.Request) {
	var q req
	if u := current(r); r.Method != "POST" || u == nil || u.Role != "admin" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&q) != nil { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	c := camByID(q.ID)
	if c.ID == "" || c.Onvif == "" { http.Error(w, "กล้องนี้ไม่ได้ตั้ง ONVIF (ติ๊กกล้องหมุนได้)", 400); return }
	l, err := fetchStreams(c)
	if err != nil { http.Error(w, err.Error(), 502); return }
	best := -1
	for i, s := range l { if s.Enc == "H264" && (best < 0 || s.W*s.H > l[best].W*l[best].H) { best = i } }
	if best < 0 { http.Error(w, "ไม่พบสตรีม H264 สำหรับภาพ HD", 502); return }
	x, _ := url.Parse(l[best].URL)
	if cu, err := url.Parse(c.URL); err == nil && cu.User != nil { x.User = cu.User } // ใช้รหัสดูภาพ ไม่ใช่รหัส ONVIF
	mu.Lock()
	for i := range db.Cameras { if db.Cameras[i].ID == c.ID { db.Cameras[i].HD = x.String() } }
	save(); startEngine()
	mu.Unlock()
	audit(r, current(r), "hd-set", c.Name+" "+l[best].Info)
	reply(w, l[best].Info)
}
