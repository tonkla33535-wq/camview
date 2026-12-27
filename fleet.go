package main

import (
	"fmt"; "html"; "net/http"; "net/url"; "regexp"; "strconv"; "strings"; "sync"; "time"
)

// Fleet คือสถานะของกล้องหนึ่งตัว ใช้ในหน้าสถานะและแผนพื้นที่ 30 วัน
type Fleet struct {
	ID, Name, Group, Brand, Model, FW, Serial, Auth, Codec, MainRes, SubRes string
	Online, PTZ                                                              bool
	MainKbps, SubKbps, ClockOff                                              int
	CardGB                                                                   float64
}

type fleetRes struct { t time.Time; f Fleet }

var fleetCache sync.Map // กันถามซ้ำถี่ๆ โดยเฉพาะตอนรหัสผิด (กล้องจะนับจำนวนครั้ง)

func tagOf(s, k string) string {
	if m := regexp.MustCompile(`<(?:\w+:)?` + k + `>([^<]*)<`).FindStringSubmatch(s); m != nil { return strings.TrimSpace(m[1]) }
	return ""
}

func fleetOne(c Camera, fresh bool) Fleet {
	f := Fleet{ID: c.ID, Name: c.Name, Group: c.Group, CardGB: c.CardGB}
	mu.Lock(); f.Online = !down[c.ID]; mu.Unlock()
	f.Codec = codecOf(c.ID)
	if c.Onvif == "" { f.Auth = "no-onvif"; return f }
	key := c.ID + "|" + c.Onvif + "|" + c.User + "|" + c.Pass
	if v, ok := fleetCache.Load(key); ok {
		r := v.(fleetRes); age := time.Since(r.t)
		if (r.f.Auth == "bad-password" && age < 10*time.Minute) || (!fresh && age < time.Minute) {
			g := r.f
			g.Name, g.Group, g.CardGB, g.Online, g.Codec = f.Name, f.Group, f.CardGB, f.Online, f.Codec
			return g
		}
	}
	base := "http://" + c.Onvif
	dev := base + "/onvif/device_service"
	info, err := soap(c, dev, `<GetDeviceInformation xmlns="http://www.onvif.org/ver10/device/wsdl"/>`)
	if err != nil {
		f.Auth = "no-response"
		if strings.Contains(err.Error(), "NotAuthorized") { f.Auth = "bad-password" }
		fleetCache.Store(key, fleetRes{time.Now(), f})
		return f
	}
	f.Auth = "ok"
	f.Brand, f.Model, f.FW, f.Serial = tagOf(info, "Manufacturer"), tagOf(info, "Model"), tagOf(info, "FirmwareVersion"), tagOf(info, "SerialNumber")
	f.ClockOff = int(skew(dev).Seconds())
	if caps, err := soap(c, dev, `<GetCapabilities xmlns="http://www.onvif.org/ver10/device/wsdl"><Category>All</Category></GetCapabilities>`); err == nil {
		f.PTZ = regexp.MustCompile(`<(?:\w+:)?PTZ>`).MatchString(caps)
		if m := regexp.MustCompile(`(?s)Media>.*?XAddr>([^<]+)<`).FindStringSubmatch(caps); m != nil {
			if x, err := url.Parse(html.UnescapeString(m[1])); err == nil {
				if prof, err := soap(c, base+x.Path, `<GetProfiles xmlns="http://www.onvif.org/ver10/media/wsdl"/>`); err == nil {
					maxPx, minPx := 0, 0
					for _, p := range regexp.MustCompile(`(?s)<(?:\w+:)?Profiles\b[^>]*>(.*?)</(?:\w+:)?Profiles>`).FindAllStringSubmatch(prof, 8) {
						w, _ := strconv.Atoi(tagOf(p[1], "Width")); h, _ := strconv.Atoi(tagOf(p[1], "Height")); kb, _ := strconv.Atoi(tagOf(p[1], "BitrateLimit"))
						px, res := w*h, fmt.Sprintf("%dx%d", w, h)
						if px == 0 { continue }
						if px > maxPx { maxPx, f.MainKbps, f.MainRes = px, kb, res }
						if minPx == 0 || px < minPx { minPx, f.SubKbps, f.SubRes = px, kb, res }
					}
				}
			}
		}
	}
	fleetCache.Store(key, fleetRes{time.Now(), f})
	return f
}

func fleetCollect(fresh bool) []Fleet {
	mu.Lock(); cams := append([]Camera(nil), db.Cameras...); mu.Unlock()
	list := []Camera{}
	for _, c := range cams { if c.NVR == "" { list = append(list, c) } }
	out := make([]Fleet, len(list))
	var wg sync.WaitGroup
	for i, c := range list { wg.Add(1); go func() { defer wg.Done(); out[i] = fleetOne(c, fresh) }() }
	wg.Wait()
	return out
}

func fleetAll(w http.ResponseWriter, r *http.Request) {
	if u := current(r); u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	l := fleetCollect(r.URL.Query().Get("fresh") == "1")
	mu.Lock(); b, at := db.Baseline, db.BaselineAt; mu.Unlock()
	reply(w, map[string]any{"cams": l, "baseline": b, "at": at})
}

func saveBaseline(w http.ResponseWriter, r *http.Request) {
	if u := current(r); r.Method != "POST" || u == nil || u.Role != "admin" || r.Header.Get("Content-Type") != "application/json" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	l := fleetCollect(false)
	mu.Lock(); db.Baseline, db.BaselineAt = l, time.Now().Format(time.RFC3339); save(); mu.Unlock()
	reply(w, true)
}
