package main

import (
	"crypto/md5"; "encoding/hex"; "fmt"; "io"; "net"; "net/http"; "net/url"
	"regexp"; "strconv"; "strings"; "sync"; "time"
)

func gb(b float64) string {
	if b < 1e9 { return fmt.Sprintf("%.0f MB", b/1e6) }
	return fmt.Sprintf("%.1f GB", b/1e9)
}

// digestGet เรียก HTTP แบบ Digest (กล้อง Dahua/Imou ใช้วิธีนี้)
func digestGet(c Camera, raw string) (string, error) { return digest(c.User, c.Pass, "GET", raw, "") }

// digest ส่งคำขอพร้อมล็อกอินแบบ Digest ใช้กับกล้องและเครื่องบันทึก
func digest(user, pass, method, raw, body string) (string, error) {
	cl := &http.Client{Timeout: 6 * time.Second}
	send := func(auth string) (*http.Response, error) {
		req, err := http.NewRequest(method, raw, strings.NewReader(body))
		if err != nil { return nil, err }
		if body != "" { req.Header.Set("Content-Type", "application/xml") }
		if auth != "" { req.Header.Set("Authorization", auth) }
		return cl.Do(req)
	}
	res, err := send("")
	if err != nil { return "", err }
	if res.StatusCode == 401 {
		h := ""
		for _, v := range res.Header.Values("Www-Authenticate") { if h == "" && strings.HasPrefix(v, "Digest") && !strings.Contains(v, "SHA-256") { h = v } } // บางเครื่องเสนอหลายวิธี
		res.Body.Close()
		if h == "" { return "", fmt.Errorf("กล้องไม่รองรับวิธีล็อกอินนี้") }
		get := func(k string) string {
			if m := regexp.MustCompile(k + `="([^"]*)"`).FindStringSubmatch(h); m != nil { return m[1] }
			return ""
		}
		u, _ := url.Parse(raw)
		md := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
		realm, nonce, cn, uri := get("realm"), get("nonce"), rnd(8), u.RequestURI()
		resp := md(md(user+":"+realm+":"+pass) + ":" + nonce + ":00000001:" + cn + ":auth:" + md(method+":"+uri))
		auth := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", qop=auth, nc=00000001, cnonce="%s", response="%s"`, user, realm, nonce, uri, cn, resp)
		if !strings.Contains(h, "qop") { // เครื่องรุ่นเก่า
			auth = fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s"`, user, realm, nonce, uri, md(md(user+":"+realm+":"+pass)+":"+nonce+":"+md(method+":"+uri)))
		}
		if o := get("opaque"); o != "" { auth += `, opaque="` + o + `"` }
		if res, err = send(auth); err != nil { return "", err }
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != 200 { return "", fmt.Errorf("กล้องตอบ %d", res.StatusCode) }
	return string(b), nil
}

const errNoCGI = "กล้องรุ่นนี้ไม่เปิดคำสั่งอ่านขนาดการ์ดให้โปรแกรมอื่น (ดูในแอป Imou Life แทน)"
const errNoSD = "กล้องตอบแต่ไม่ส่งข้อมูลการ์ด (ตรวจว่าใส่การ์ดและฟอร์แมตแล้ว)"
const errAuth, errSilent = "รหัส ONVIF ไม่ถูกต้อง ให้แก้ไขกล้องตัวนี้", "กล้องไม่ตอบกลับ (อาจไม่ได้ใส่การ์ด หรือรุ่นนี้ไม่รองรับ)"

type sdRes struct { t time.Time; used, tot float64; err error }

var sdCache sync.Map // เก็บผลไว้ กันลองรหัสผิดซ้ำจนกล้องล็อก

func sdFetch(c Camera) (used, tot float64, err error) {
	b, err := digestGet(c, "http://"+c.Onvif+"/cgi-bin/storageDevice.cgi?action=getDeviceAllInfo")
	if err != nil {
		if err.Error() == "กล้องตอบ 401" { return 0, 0, fmt.Errorf(errAuth) }
		if strings.Contains(err.Error(), "Timeout") || strings.Contains(err.Error(), "deadline") {
			// ลองถามคำสั่งพื้นฐานของ Dahua เพื่อแยกว่ากล้องไม่รองรับเลย หรือรองรับแต่ไม่ตอบเรื่องการ์ด
			if _, perr := digestGet(c, "http://"+c.Onvif+"/cgi-bin/magicBox.cgi?action=getSystemInfo"); perr == nil { return 0, 0, fmt.Errorf(errNoSD) }
			return 0, 0, fmt.Errorf(errNoCGI)
		}
		return 0, 0, err
	}
	sum := func(k string) (t float64) {
		for _, m := range regexp.MustCompile(k+`=([0-9.eE+]+)`).FindAllStringSubmatch(b, -1) { v, _ := strconv.ParseFloat(m[1], 64); t += v }
		return
	}
	if tot = sum("TotalBytes"); tot == 0 { return 0, 0, fmt.Errorf("ไม่พบการ์ดหรือกล้องไม่รองรับ") }
	return sum("UsedBytes"), tot, nil
}

func sdBytes(c Camera, fresh bool) (float64, float64, error) {
	key := c.ID + "|" + c.Onvif + "|" + c.User + "|" + c.Pass
	if v, ok := sdCache.Load(key); ok {
		r := v.(sdRes); age := time.Since(r.t)
		if (r.err != nil && r.err.Error() == errAuth && age < 10*time.Minute) || (!fresh && age < time.Minute) { return r.used, r.tot, r.err }
	}
	used, tot, err := sdFetch(c)
	sdCache.Store(key, sdRes{time.Now(), used, tot, err})
	return used, tot, err
}

func sdInfo(c Camera) (string, error) {
	used, tot, err := sdBytes(c, true)
	if err != nil { return "", err }
	return fmt.Sprintf("%s / %s (%.0f%%)", gb(used), gb(tot), used/tot*100), nil
}

// info ข้อมูลกล้องและพื้นที่เก็บ (เฉพาะผู้ดูแล ไม่ส่งรหัสใดๆ)
func info(w http.ResponseWriter, r *http.Request) {
	if u := current(r); u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	c := camByID(r.URL.Query().Get("id"))
	if c.ID == "" { http.NotFound(w, r); return }
	rows := [][2]string{}
	if cd := codecOf(c.ID); cd != "" { rows = append(rows, [2]string{"ชนิดภาพ", cd}) }
	if c.Onvif == "" {
		rows = append(rows, [2]string{"ONVIF", "ยังไม่ได้ตั้งรหัสควบคุม"})
		reply(w, rows); return
	}
	host, port, _ := net.SplitHostPort(c.Onvif)
	rows = append(rows, [2]string{"IP ของกล้อง", host}, [2]string{"พอร์ต ONVIF", port})
	all, ok := "", true
	for _, q := range []string{"GetDeviceInformation", "GetNetworkInterfaces"} {
		out, err := soap(c, "http://"+c.Onvif+"/onvif/device_service", "<"+q+` xmlns="http://www.onvif.org/ver10/device/wsdl"/>`)
		if err != nil { rows = append(rows, [2]string{"ข้อมูลจากกล้อง", "อ่านไม่ได้: " + err.Error()}); ok = false; break }
		all += out
	}
	if ok {
		for _, t := range [][2]string{{"ยี่ห้อ", "Manufacturer"}, {"รุ่น", "Model"}, {"เฟิร์มแวร์", "FirmwareVersion"}, {"หมายเลขซีเรียล", "SerialNumber"}, {"MAC", "HwAddress"}} {
			if m := regexp.MustCompile(`<(?:\w+:)?` + t[1] + `>([^<]+)<`).FindStringSubmatch(all); m != nil { rows = append(rows, [2]string{t[0], m[1]}) }
		}
	}
	if sd, err := sdInfo(c); err != nil { rows = append(rows, [2]string{"การ์ดความจำในกล้อง", "อ่านไม่ได้: " + err.Error()}) } else { rows = append(rows, [2]string{"การ์ดความจำในกล้อง", sd}) }
	reply(w, rows)
}

// sdAll สรุปพื้นที่การ์ดในตัวกล้องทุกตัว สำหรับหน้าแดชบอร์ด (เฉพาะผู้ดูแล)
func sdAll(w http.ResponseWriter, r *http.Request) {
	if u := current(r); u == nil || u.Role != "admin" { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	fresh := r.URL.Query().Get("fresh") == "1"
	mu.Lock(); cams := append([]Camera(nil), db.Cameras...); mu.Unlock()
	type row struct{ ID, Name, Group string; Used, Total float64; Err string }
	out := make([]row, len(cams))
	var wg sync.WaitGroup
	for i, c := range cams {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = row{ID: c.ID, Name: c.Name, Group: c.Group}
			if c.NVR != "" { out[i].Err = "ช่องของเครื่องบันทึก (ไม่มีข้อมูลการ์ดในกล้อง)"; return }
			if c.Onvif == "" { out[i].Err = "ยังไม่ได้ตั้งรหัสควบคุม (ONVIF)"; return }
			used, tot, err := sdBytes(c, fresh)
			if err != nil { out[i].Err = err.Error() } else { out[i].Used, out[i].Total = used, tot }
		}()
	}
	wg.Wait()
	reply(w, out)
}

// codecOf อ่านชนิดภาพที่กล้องส่งมาจากตัวรับภาพ (มีค่าเมื่อกำลังมีคนดูหรือบันทึกอยู่)
func codecOf(id string) string {
	res, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://127.0.0.1:1984/api/streams?src=" + id)
	if err != nil { return "" }
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	m := regexp.MustCompile(`video, [a-z]+, ([A-Za-z0-9]+)`).FindSubmatch(b)
	if m == nil { return "" }
	c := string(m[1])
	if c == "H265" || c == "HEVC" { c += " — เบราว์เซอร์อาจเล่นไม่ได้ ให้ใช้สตรีม H.264" }
	return c
}
