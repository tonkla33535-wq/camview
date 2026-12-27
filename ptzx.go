package main

import (
	"encoding/json"; "fmt"; "html"; "io"; "net/http"; "net/url"; "regexp"
)

// ptzSession หา profile token และที่อยู่บริการ PTZ ของกล้อง (ใช้แคชเดียวกับ ptz)
func ptzSession(c Camera) (ptzInfo, error) {
	if c.Onvif == "" { return ptzInfo{}, fmt.Errorf("กล้องนี้ไม่ได้ตั้ง ONVIF") }
	key := c.ID + c.Onvif + c.User + c.Pass
	if v, ok := ptzCache.Load(key); ok { return v.(ptzInfo), nil }
	base := "http://" + c.Onvif
	caps, err := soap(c, base+"/onvif/device_service", `<GetCapabilities xmlns="http://www.onvif.org/ver10/device/wsdl"><Category>All</Category></GetCapabilities>`)
	if err != nil { return ptzInfo{}, err }
	addr := func(k string) string {
		m := regexp.MustCompile(`(?s)<(?:\w+:)?` + k + `>.*?XAddr>([^<]+)<`).FindStringSubmatch(caps)
		if m == nil { return "" }
		x, err := url.Parse(html.UnescapeString(m[1]))
		if err != nil { return "" }
		return base + x.Path
	}
	i := ptzInfo{media: addr("Media"), ptz: addr("PTZ")}
	if i.media == "" || i.ptz == "" { return ptzInfo{}, fmt.Errorf("กล้องไม่รองรับ PTZ") }
	prof, err := soap(c, i.media, `<GetProfiles xmlns="http://www.onvif.org/ver10/media/wsdl"/>`)
	if err != nil { return ptzInfo{}, err }
	m := regexp.MustCompile(`Profiles[^>]*?token="([^"<>&]+)"`).FindStringSubmatch(prof)
	if m == nil { return ptzInfo{}, fmt.Errorf("ไม่พบโปรไฟล์") }
	i.tok = m[1]
	ptzCache.Store(key, i)
	return i, nil
}

var tokenRx = regexp.MustCompile(`^[A-Za-z0-9_.\-]{1,40}$`)

// presetsH จุดหมุนที่ตั้งไว้ล่วงหน้า: ดู/ไปที่จุด (ผู้ควบคุมขึ้นไป) บันทึก/ลบจุด (ผู้ดูแล)
func presetsH(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	if u == nil || u.Role == "viewer" { http.Error(w, "ไม่มีสิทธิ์ควบคุม", 403); return }
	var q req
	if r.Method == "GET" { q.ID = r.URL.Query().Get("id"); q.Action = "list" } else if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&q) != nil { http.Error(w, "คำขอไม่ถูกต้อง", 400); return }
	c := camByID(q.ID)
	if !canSee(u, c) { http.Error(w, "ไม่มีสิทธิ์", 403); return }
	i, err := ptzSession(c)
	if err != nil { http.Error(w, "สั่งกล้องไม่ได้: "+err.Error(), 502); return }
	ns := `xmlns="http://www.onvif.org/ver20/ptz/wsdl"`
	switch q.Action {
	case "list":
		out, err := soap(c, i.ptz, fmt.Sprintf(`<GetPresets %s><ProfileToken>%s</ProfileToken></GetPresets>`, ns, i.tok))
		if err != nil { http.Error(w, "สั่งกล้องไม่ได้: "+err.Error(), 502); return }
		type P struct{ Token, Name string }
		l := []P{}
		for _, p := range regexp.MustCompile(`(?s)<(?:\w+:)?Preset\b([^>]*)>(.*?)</(?:\w+:)?Preset>`).FindAllStringSubmatch(out, 50) {
			if t := regexp.MustCompile(`token="([^"]+)"`).FindStringSubmatch(p[1]); t != nil { l = append(l, P{t[1], html.UnescapeString(tagOf(p[2], "Name"))}) }
		}
		reply(w, l); return
	case "goto":
		if !tokenRx.MatchString(q.Token) { http.Error(w, "คำขอไม่ถูกต้อง", 400); return }
		_, err = soap(c, i.ptz, fmt.Sprintf(`<GotoPreset %s><ProfileToken>%s</ProfileToken><PresetToken>%s</PresetToken></GotoPreset>`, ns, i.tok, q.Token))
		audit(r, u, "preset", c.Name+" go "+q.Token)
	case "set", "remove":
		if u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
		if q.Action == "set" {
			n := []rune(q.Name)
			if len(n) == 0 || len(n) > 30 { http.Error(w, "ชื่อจุดยาว 1–30 ตัวอักษร", 400); return }
			_, err = soap(c, i.ptz, fmt.Sprintf(`<SetPreset %s><ProfileToken>%s</ProfileToken><PresetName>%s</PresetName></SetPreset>`, ns, i.tok, html.EscapeString(string(n))))
		} else {
			if !tokenRx.MatchString(q.Token) { http.Error(w, "คำขอไม่ถูกต้อง", 400); return }
			_, err = soap(c, i.ptz, fmt.Sprintf(`<RemovePreset %s><ProfileToken>%s</ProfileToken><PresetToken>%s</PresetToken></RemovePreset>`, ns, i.tok, q.Token))
		}
		audit(r, u, "preset", c.Name+" "+q.Action+" "+q.Name+q.Token)
	default:
		http.Error(w, "คำขอไม่ถูกต้อง", 400); return
	}
	if err != nil { http.Error(w, "สั่งกล้องไม่ได้: "+err.Error(), 502); return }
	reply(w, true)
}
