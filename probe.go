package main

import (
	"bufio"; "crypto/md5"; "encoding/base64"; "encoding/hex"; "encoding/json"; "fmt"; "io"; "net"; "net/http"; "net/url"
	"regexp"; "strconv"; "strings"; "time"
)

func rtspDescribe(raw string) (int, string, error) {
	u, err := url.Parse(raw)
	if err != nil { return 0, "", err }
	host := u.Host
	if u.Port() == "" { host = net.JoinHostPort(u.Hostname(), "554") }
	conn, err := net.DialTimeout("tcp", host, 5*time.Second)
	if err != nil { return 0, "", err }
	defer conn.Close()
	uri := (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path, RawQuery: u.RawQuery}).String()
	br := bufio.NewReader(conn)
	send := func(cseq int, auth string) (int, map[string]string, string, error) {
		conn.SetDeadline(time.Now().Add(6 * time.Second))
		fmt.Fprintf(conn, "DESCRIBE %s RTSP/1.0\r\nCSeq: %d\r\nUser-Agent: camview\r\nAccept: application/sdp\r\n%s\r\n", uri, cseq, auth)
		line, err := br.ReadString('\n')
		if err != nil { return 0, nil, "", err }
		var code int
		fmt.Sscanf(line, "RTSP/1.0 %d", &code)
		h := map[string]string{}
		for {
			l, err := br.ReadString('\n')
			if err != nil { return 0, nil, "", err }
			if l = strings.TrimSpace(l); l == "" { break }
			if i := strings.Index(l, ":"); i > 0 { if k := strings.ToLower(l[:i]); k != "www-authenticate" || !strings.HasPrefix(h[k], "Digest") { h[k] = strings.TrimSpace(l[i+1:]) } }
		}
		body := ""
		if n, _ := strconv.Atoi(h["content-length"]); n > 0 && n < 1<<16 { b := make([]byte, n); io.ReadFull(br, b); body = string(b) }
		return code, h, body, nil
	}
	code, h, body, err := send(1, "")
	if err != nil { return 0, "", err }
	if code == 401 && u.User != nil {
		user, pw := u.User.Username(), ""
		pw, _ = u.User.Password()
		wa, auth := h["www-authenticate"], ""
		if strings.HasPrefix(wa, "Digest") {
			get := func(k string) string { if m := regexp.MustCompile(k + `="([^"]*)"`).FindStringSubmatch(wa); m != nil { return m[1] }; return "" }
			md := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
			realm, nonce := get("realm"), get("nonce")
			ha1, ha2 := md(user+":"+realm+":"+pw), md("DESCRIBE:"+uri)
			if strings.Contains(wa, "qop") {
				cn := rnd(8)
				auth = fmt.Sprintf("Authorization: Digest username=\"%s\", realm=\"%s\", nonce=\"%s\", uri=\"%s\", qop=auth, nc=00000001, cnonce=\"%s\", response=\"%s\"\r\n", user, realm, nonce, uri, cn, md(ha1+":"+nonce+":00000001:"+cn+":auth:"+ha2))
			} else {
				auth = fmt.Sprintf("Authorization: Digest username=\"%s\", realm=\"%s\", nonce=\"%s\", uri=\"%s\", response=\"%s\"\r\n", user, realm, nonce, uri, md(ha1+":"+nonce+":"+ha2))
			}
		} else if strings.HasPrefix(wa, "Basic") {
			auth = "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pw)) + "\r\n"
		}
		if auth != "" { code, _, body, err = send(2, auth) }
	}
	return code, body, err
}

// probe ทดสอบที่อยู่สตรีมก่อนเพิ่มกล้อง แล้วบอกสาเหตุเป็นภาษาคน (เฉพาะผู้ดูแล)
func probe(w http.ResponseWriter, r *http.Request) {
	var q req
	if u := current(r); r.Method != "POST" || u == nil || u.Role != "admin" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&q) != nil { http.Error(w, "เฉพาะผู้ดูแล", 403); return }
	x, err := url.Parse(q.Camera.URL)
	if err != nil || x.Host == "" || (x.Scheme != "rtsp" && x.Scheme != "http" && x.Scheme != "https") { reply(w, map[string]any{"ok": false, "msg": "ที่อยู่ไม่ถูกต้อง (ต้องขึ้นต้นด้วย rtsp:// หรือ http://)"}); return }
	res := func(ok bool, m string) { reply(w, map[string]any{"ok": ok, "msg": m}) }
	if x.Scheme != "rtsp" {
		c := &http.Client{Timeout: 6 * time.Second}
		resp, err := c.Get(q.Camera.URL)
		if err != nil { res(false, "ติดต่อ IP นี้ไม่ได้ (IP ผิด กล้องปิด หรืออยู่คนละวงเครือข่าย)"); return }
		resp.Body.Close()
		if resp.StatusCode == 401 { res(false, "ติดต่อกล้องได้ แต่ชื่อผู้ใช้หรือรหัสผ่านไม่ถูก"); return }
		res(resp.StatusCode < 400, fmt.Sprintf("กล้องตอบกลับ %d", resp.StatusCode)); return
	}
	code, sdp, err := rtspDescribe(q.Camera.URL)
	if err != nil {
		if ne, ok := err.(net.Error); ok && ne.Timeout() { res(false, "ติดต่อ IP นี้ไม่ได้ (IP ผิด กล้องปิด หรืออยู่คนละวงเครือข่าย)"); return }
		if strings.Contains(err.Error(), "refused") { res(false, "กล้องไม่เปิดพอร์ตนี้ (ต้องเปิด RTSP ในตั้งค่ากล้อง หรือพอร์ตไม่ใช่ที่กำหนด)"); return }
		res(false, "ติดต่อ IP นี้ไม่ได้ (IP ผิด กล้องปิด หรืออยู่คนละวงเครือข่าย)"); return
	}
	switch {
	case code == 200:
		c := "H264"
		if strings.Contains(sdp, "H265") || strings.Contains(sdp, "HEVC") { c = "H265 — เบราว์เซอร์อาจเล่นไม่ได้ ให้ใช้สตรีม H.264" }
		res(true, "ติดต่อกล้องได้ ภาพขึ้นปกติ ("+c+")")
	case code == 401: res(false, "ติดต่อกล้องได้ แต่ชื่อผู้ใช้หรือรหัสผ่านไม่ถูก")
	case code == 404: res(false, "ติดต่อกล้องได้ แต่เส้นทางสตรีมไม่ถูก (อาจเลือกยี่ห้อผิด ลอง \"ตรวจอัตโนมัติ\")")
	default: res(false, fmt.Sprintf("กล้องตอบกลับ %d", code))
	}
}
