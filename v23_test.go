package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/xml"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeMP4 สร้างวิดีโอแบบเดียวกับ go2rtc: 10 ภาพต่อวินาที ภาพเต็มทุก 2 วินาที size(วินาที) = ขนาดภาพ
func fakeMP4(secs int, start uint64, res byte, size func(int) int) []byte {
	mvhd := make([]byte, 100)
	be.PutUint32(mvhd[12:], 1000)
	tkhd := make([]byte, 84)
	be.PutUint32(tkhd[12:], 1)
	mdhd := make([]byte, 24)
	be.PutUint32(mdhd[12:], 90000)
	hdlr := append(make([]byte, 8), "vide\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"...)
	empty := func(t string) []byte { return box4(t, make([]byte, 8)) }
	stbl := box4("stbl", box4("stsd", []byte{0, 0, 0, 0, 0, 0, 0, 0, res}), empty("stts"), empty("stsc"), empty("stsz"), empty("stco"))
	b := append(box4("ftyp", []byte("isom\x00\x00\x02\x00")), box4("moov", box4("mvhd", mvhd), box4("trak", box4("tkhd", tkhd), box4("mdia", box4("mdhd", mdhd), box4("hdlr", hdlr), box4("minf", stbl))), box4("mvex", make([]byte, 32)))...)
	for i := 0; i < secs*10; i++ {
		n, fl := size(i/10), uint32(0x01010000)
		if i%20 == 0 {
			n, fl = 9000, 0x02000000
		}
		data := bytes.Repeat([]byte{byte(i)}, n)
		b = append(b, box4("moof", empty("mfhd"), box4("traf", box4("tfhd", words(0x020038, 1, 9000, uint32(n), fl)), box4("tfdt", words(1<<24), be.AppendUint64(nil, start+uint64(i)*9000)), box4("trun", words(1, 1, 108))))...)
		b = append(b, box4("mdat", data)...)
	}
	return b
}

func still(int) int { return 500 + rand.Intn(60) }

func TestMotionKeepsNeighbours(t *testing.T) {
	fresh(t)
	clear(motions)
	d := filepath.Join(recRoot(), "c1")
	os.MkdirAll(d, 0700)
	n := 0
	clip := func(only bool, f func(int) int) string {
		n++
		p := filepath.Join(d, fmt.Sprintf("20260101-%02d%02d00.mp4", n/60, n%60))
		os.WriteFile(p, fakeMP4(60, 0, 1, f), 0600)
		clipDone("c1", p, levelsOf(p), only)
		return p
	}
	has := func(p string) bool { _, err := os.Stat(p); return err == nil }
	all := []string{}
	for range 31 { // นิ่งตลอดแต่ยังไม่เคยจับการเคลื่อนไหวได้: ห้ามลบ
		all = append(all, clip(true, still))
	}
	for _, p := range all {
		if !has(p) {
			t.Fatal("ลบทั้งที่ยังไม่รู้ว่าจับกล้องนี้ได้ไหม")
		}
	}
	event := clip(true, func(s int) int {
		if s > 20 && s < 30 {
			return 2500
		}
		return still(s)
	})
	after, quiet1, quiet2, before := clip(true, still), clip(true, still), clip(true, still), clip(true, still)
	event2 := clip(true, func(s int) int { return 2500 }) // ขยับตลอดทั้งคลิปก็ต้องจับได้
	spike := func(s int) int {
		if s == 30 {
			return 4000
		}
		return still(s)
	}
	clip(true, still)
	q3 := clip(true, spike)
	clip(true, still)
	clip(true, still)
	if !has(all[30]) || !has(event) || !has(after) || has(quiet1) || has(quiet2) || !has(before) || !has(event2) || has(q3) {
		t.Fatal(has(all[30]), has(event), has(after), has(quiet1), has(quiet2), has(before), has(event2), has(q3))
	}
	m := readMotion("c1")
	if len(m) != 2 || m[filepath.Base(event)][0] != 21 || m[filepath.Base(event)][1] != 9 {
		t.Fatal(m)
	}
	always := clip(false, still)
	clip(false, still)
	os.WriteFile(filepath.Join(d, "bad.mp4"), []byte("xx"), 0600)
	clipDone("c1", filepath.Join(d, "bad.mp4"), nil, true)
	clip(true, still)
	if !has(always) || !has(filepath.Join(d, "bad.mp4")) {
		t.Fatal("ลบคลิปที่ห้ามลบ")
	}
}

func levelsOf(path string) []float64 {
	f, _ := os.Open(path)
	defer f.Close()
	r, err := newMP4(f)
	if err != nil {
		return nil
	}
	m := &meter{}
	for {
		x, err := r.next()
		if err != nil {
			return m.levels()
		}
		if !x.key {
			m.add(sec(r.tracks, x), x.size)
		}
	}
}

// ห้องที่มีคนเคลื่อนไหวต่อเนื่องหลายชั่วโมงต้องไม่ถูกเรียนรู้ว่าเป็นภาพนิ่ง
func TestLongMotionIsNotQuiet(t *testing.T) {
	s := &motionState{}
	min := func(v float64) (l []float64) {
		for range 60 {
			l = append(l, v)
		}
		return
	}
	for range 60 {
		s.moving(min(500), 0)
	}
	for i := range 600 {
		if _, n := s.moving(min(2500), 0); n == 0 {
			t.Fatal("มองว่านิ่งหลังเคลื่อนไหวต่อเนื่อง", i, "นาที")
		}
	}
	if _, n := s.moving(min(500), 0); n != 0 {
		t.Fatal("ภาพนิ่งต้องยังเป็นภาพนิ่ง")
	}
}

func TestCutFiles(t *testing.T) {
	fresh(t)
	d := filepath.Join(recRoot(), "c1")
	os.MkdirAll(d, 0700)
	at := time.Date(2026, 1, 1, 8, 0, 0, 0, time.Local)
	put := func(at time.Time, secs int, res byte) {
		os.WriteFile(filepath.Join(d, at.Format("20060102-150405")+".mp4"), fakeMP4(secs, 0, res, func(int) int { return 100 }), 0600)
	}
	put(at, 60, 1)
	put(at.Add(60*time.Second), 60, 1)
	put(at.Add(180*time.Second), 60, 1) // ขาดไปหนึ่งนาที
	cut := func(a, b int) (*mp4Writer, time.Time, float64, error) {
		f, _ := os.Create(filepath.Join(t.TempDir(), "o.mp4"))
		t.Cleanup(func() { f.Close() })
		w := newMP4Writer(f)
		first, gap, err := cutFiles(context.Background(), w, "c1", at.Add(time.Duration(a)*time.Second), at.Add(time.Duration(b)*time.Second), func(float64) {})
		return w, first, gap, err
	}
	w, first, gap, err := cut(31, 90)
	if err != nil || gap != 0 || !first.Equal(at.Add(30*time.Second)) || w.seconds() < 59.9 || w.seconds() > 60.1 {
		t.Fatal(first, gap, err, w.seconds())
	}
	if err := w.close(first); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(w.f.Name())
	if s := w.samples[1]; !s[0].key || len(s) != 600 || b[s[25].off] != byte(325&0xff) {
		t.Fatal("ตำแหน่งภาพผิด")
	}
	b = b[bytes.LastIndex(b, []byte("moov"))-4:]
	if x := find4(b, "moov", "trak", "mdia", "minf", "stbl", "stsz"); len(x) != 12+600*4 || find4(b, "moov", "mvex") != nil {
		t.Fatal("สารบัญผิด", len(x))
	}
	if _, _, gap, err = cut(60, 240); err != nil || gap < 58 || gap > 62 {
		t.Fatal(gap, err)
	}
	if w, _, _, _ = cut(3000, 3100); w.close(at) == nil {
		t.Fatal("ไม่มีวิดีโอต้องแจ้ง")
	}
	put(at.Add(240*time.Second), 60, 2)
	if w, _, _, err = cut(200, 280); err != errMixed || w.seconds() < 39 {
		t.Fatal(err, w.seconds())
	}
}

func TestClipAccess(t *testing.T) {
	fresh(t)
	db.Users = []User{{Name: "a", Role: "admin"}}
	db.Cameras = []Camera{{ID: "c1"}}
	post := func(body string) int {
		w := httptest.NewRecorder()
		clipH(w, asAdmin(local("POST", "/app/clip", body)))
		return w.Code
	}
	if c := post(`{"id":"c1","day":"20260101","from":0,"to":7300}`); c != 400 {
		t.Fatal(c)
	}
	if c := post(`{"id":"c9","day":"20260101","from":0,"to":60}`); c != 403 {
		t.Fatal(c)
	}
	mu.Lock()
	clipJobs["j"] = &clipJob{user: "other", cam: "c1", State: "done", born: time.Now()}
	mu.Unlock()
	w := httptest.NewRecorder()
	clipH(w, asAdmin(local("GET", "/app/clip?job=j&get=1", "")))
	delete(clipJobs, "j")
	if w.Code != 404 {
		t.Fatal("ดูไฟล์ของคนอื่นได้", w.Code)
	}
}

func TestParseARP(t *testing.T) {
	win := "Interface: 192.168.1.5 --- 0x4\r\n  Internet Address      Physical Address      Type\r\n  192.168.1.9           3c-ef-8c-01-02-03     dynamic\r\n  192.168.1.255         ff-ff-ff-ff-ff-ff     static\r\n"
	lin := "IP address       HW type     Flags       HW address            Mask     Device\n192.168.1.9      0x1         0x2         3c:ef:8c:01:02:03     *        eth0\n192.168.1.10     0x1         0x0         00:00:00:00:00:00     *        eth0\n"
	for _, s := range []string{win, lin} {
		if m := parseARP(s); len(m) != 1 || m["192.168.1.9"] != "3c:ef:8c:01:02:03" {
			t.Fatal(m)
		}
	}
}

func TestFollowMoved(t *testing.T) {
	fresh(t)
	clear(moveNext)
	clear(moveTried)
	oa, os_, ok := arpTable, sweep, streamOK
	defer func() { arpTable, sweep, streamOK = oa, os_, ok }()
	table, tries := map[string]string{"10.0.0.5": "aa:00:00:00:00:05", "10.0.0.6": "aa:00:00:00:00:06"}, 0
	arpTable = func() map[string]string { return table }
	sweep = func(string, string) {}
	good := true
	streamOK = func(string) bool { tries++; return good }
	db.Recorders = []Recorder{{ID: "r1", IP: "10.0.0.6"}}
	db.Cameras = []Camera{{ID: "c1", Name: "A", URL: "rtsp://u:p%23@10.0.0.5:554/s", HD: "rtsp://u:p%23@10.0.0.5:554/h", Onvif: "10.0.0.5:80"}, {ID: "c2", NVR: "r1", URL: "rtsp://u:p@10.0.0.6:554/1"}, {ID: "c3", NVR: "r1", URL: "rtsp://u:p@10.0.0.6:554/2"}}
	followMoved()
	if db.Cameras[0].MAC != "aa:00:00:00:00:05" || tries != 0 {
		t.Fatal("ต้องจำ MAC และไม่ลองอะไรเมื่อกล้องปกติ")
	}
	down["c1"], down["c2"], down["c3"] = true, true, true
	table = map[string]string{"10.0.0.50": "aa:00:00:00:00:05", "10.0.0.60": "aa:00:00:00:00:06"}
	followMoved()
	if c := db.Cameras[0]; c.URL != "rtsp://u:p%23@10.0.0.50:554/s" || c.HD != "rtsp://u:p%23@10.0.0.50:554/h" || c.Onvif != "10.0.0.50:80" {
		t.Fatal(c)
	}
	if db.Recorders[0].IP != "10.0.0.60" || !strings.Contains(db.Cameras[2].URL, "10.0.0.60") || tries != 2 {
		t.Fatal(db.Recorders, db.Cameras[2].URL, tries)
	}
	// เราเตอร์แจก IP สลับกัน: ทุกตัวยังตอบ แต่ต้องได้ภาพถูกกล้อง
	clear(down)
	clear(moveNext)
	table = map[string]string{"10.0.0.60": "aa:00:00:00:00:05", "10.0.0.50": "aa:00:00:00:00:06"}
	followMoved()
	if camHost(db.Cameras[0]) != "10.0.0.60" || camHost(db.Cameras[1]) != "10.0.0.50" || camHost(db.Cameras[2]) != "10.0.0.50" || db.Recorders[0].IP != "10.0.0.50" || tries != 4 {
		t.Fatal("IP สลับกัน", db.Cameras, db.Recorders, tries)
	}
	followMoved()
	if tries != 4 || db.Cameras[0].MAC != "aa:00:00:00:00:05" {
		t.Fatal("ต้องนิ่งหลังแก้แล้ว")
	}
	table = map[string]string{"10.0.0.60": "aa:00:00:00:00:99", "10.0.0.50": "aa:00:00:00:00:06"} // เปลี่ยนกล้องตัวใหม่ที่ IP เดิม
	followMoved()
	if db.Cameras[0].MAC != "aa:00:00:00:00:99" || camHost(db.Cameras[0]) != "10.0.0.60" {
		t.Fatal("ต้องจำกล้องตัวใหม่", db.Cameras[0])
	}
	db.Cameras[0].MAC, db.Cameras[0].URL = "aa:00:00:00:00:05", "rtsp://u:p@10.0.0.50:554/s"
	db.Cameras, down["c1"] = db.Cameras[:1], true
	tries = 2
	table = map[string]string{"10.0.0.70": "aa:00:00:00:00:05", "10.0.0.71": "aa:00:00:00:00:05"} // MAC ซ้ำสองเครื่อง: ไม่เดา
	clear(moveNext)
	followMoved()
	if tries != 2 || !strings.Contains(db.Cameras[0].URL, "10.0.0.50") {
		t.Fatal("ต้องไม่เดาเมื่อไม่แน่ใจ")
	}
}

func TestBothProtocols(t *testing.T) {
	fresh(t)
	tlsLeaf = nil
	defer func() { tlsLeaf = nil }()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := server(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.TLS != nil, cookieName(r)) }))
	go s.Serve(bothOn(ln))
	defer s.Close()
	idle, _ := net.Dial("tcp", ln.Addr().String()) // ต่อแล้วเงียบ ต้องไม่ทำให้คนอื่นรอ
	defer idle.Close()
	ca, _, err := rootCA()
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	cl := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	for u, want := range map[string]string{"http://": "falses", "https://": "truess"} {
		res, err := cl.Get(u + ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		if strings.ReplaceAll(string(b), " ", "") != want {
			t.Fatal(u, string(b))
		}
	}
	ca2, _, _ := rootCA()
	if !ca.Equal(ca2) {
		t.Fatal("ใบหลักต้องไม่เปลี่ยนทุกครั้ง")
	}
}

func TestSecureOnly(t *testing.T) {
	fresh(t)
	defer httpsOnly.Store(false)
	do := func(method, host, path, from string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Host, r.RemoteAddr = host, from+":5"
		w := httptest.NewRecorder()
		if !secureOnly(w, r) {
			w.Code = 0
		}
		return w
	}
	if do("GET", "192.168.1.5:8080", "/", "192.168.1.9").Code != 0 {
		t.Fatal("ยังไม่เปิดต้องไม่บังคับ")
	}
	httpsOnly.Store(true)
	if w := do("GET", "192.168.1.5:8080", "/x?a=1", "192.168.1.9"); w.Code != 307 || w.Header().Get("Location") != "https://192.168.1.5:8080/x?a=1" {
		t.Fatal(w.Code, w.Header())
	}
	if do("POST", "192.168.1.5:8080", "/app/login", "192.168.1.9").Code != 403 || do("GET", "evil.com", "/", "192.168.1.9").Code != 403 || do("GET", "localhost:8080", "/", "127.0.0.1").Code != 0 || do("GET", "192.168.1.5:8080", "/app/ca.crt", "192.168.1.9").Code != 0 {
		t.Fatal("กติกาผิด")
	}
}

func TestBootXML(t *testing.T) {
	s := bootXML("S-1-5-21-1-2-3-1001", `C:\Users\ก & ข\camview.exe`)
	var v struct {
		Exec string `xml:"Actions>Exec>Command"`
		Dir  string `xml:"Actions>Exec>WorkingDirectory"`
	}
	if err := xml.Unmarshal([]byte(s), &v); err != nil || v.Exec != `C:\Users\ก & ข\camview.exe` {
		t.Fatal(err, v)
	}
	if sidRx.MatchString(`S-1-5-21-1"`) || !sidRx.MatchString("S-1-5-21-1-2-3-1001") {
		t.Fatal("ตรวจ SID ผิด")
	}
}

func TestCameraEvents(t *testing.T) {
	msg := func(topic, item string) string {
		return `<wsnt:NotificationMessage><wsnt:Topic Dialect="x">` + topic + `</wsnt:Topic><wsnt:Message><tt:Message PropertyOperation="Changed"><tt:Source><tt:SimpleItem Name="Source" Value="0"/></tt:Source><tt:Data><tt:SimpleItem ` + item + `/></tt:Data></tt:Message></wsnt:Message></wsnt:NotificationMessage>`
	}
	got := parseEvents(msg("tns1:RuleEngine/CellMotionDetector/Motion", `Name="IsMotion" Value="true"`) + msg("tns1:Device/Trigger/DigitalInput", `Name="LogicalState" Value="true"`) + msg("tns1:VideoSource/MotionAlarm", `Value="false" Name="State"`))
	if fmt.Sprint(got) != "[true false]" {
		t.Fatal(got)
	}
	at := time.Now().Add(-5 * time.Minute)
	e := &eventCam{}
	e.note(true, at.Add(20*time.Second))
	e.note(true, at.Add(25*time.Second))
	e.note(false, at.Add(30*time.Second))
	e.note(true, at.Add(100*time.Second))
	eventMu.Lock()
	eventCams["cx"] = e
	eventMu.Unlock()
	defer delete(eventCams, "cx")
	if a, n := eventMotion("cx", at, at.Add(time.Minute)); a != 20 || n != 11 {
		t.Fatal(a, n)
	}
	if _, n := eventMotion("cx", at.Add(40*time.Second), at.Add(90*time.Second)); n != 0 {
		t.Fatal(n)
	}
	if a, n := eventMotion("cx", at.Add(120*time.Second), at.Add(180*time.Second)); a != 0 || n != 61 {
		t.Fatal("ยังเคลื่อนไหวอยู่", a, n)
	}
}

// ไฟล์เสียแบบไหนก็ต้องไม่ทำให้โปรแกรมปิด
func TestBrokenMP4(t *testing.T) {
	good := fakeMP4(1, 5, 1, func(int) int { return 20 })
	o, _ := os.Create(filepath.Join(t.TempDir(), "o"))
	defer o.Close()
	frames := 0
	for i := range 30000 {
		b := bytes.Clone(good)
		for range 1 + rand.Intn(4) {
			b[rand.Intn(len(b))] = []byte{0, 1, 0xff, byte(rand.Intn(256))}[rand.Intn(4)]
		}
		if i%3 == 0 {
			b = b[:rand.Intn(len(b))]
		}
		m, err := newMP4(bytes.NewReader(b))
		if err != nil {
			continue
		}
		o.Seek(0, 0)
		w := newMP4Writer(o)
		w.part(m)
		for {
			x, err := m.next()
			if err != nil {
				break
			}
			frames++
			if _, ok := m.tracks[x.track]; ok {
				w.add(x)
			}
			x.shift(3)
			x.bytes()
		}
		w.close(time.Now())
	}
	if frames < 10000 {
		t.Fatal("ทดสอบได้ไม่ลึกพอ", frames)
	}
}

// ต่อแล้วเงียบหลายร้อยสายพร้อมกัน คนอื่นต้องยังเข้าได้ทั้งสองแบบ
func TestManyIdleConnections(t *testing.T) {
	fresh(t)
	tlsLeaf = nil
	defer func() { tlsLeaf = nil }()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := server(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	go s.Serve(bothOn(ln))
	defer s.Close()
	for i := range 200 {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if i%2 == 0 {
			c.Write([]byte{0x16, 3}) // เริ่ม TLS แล้วหยุด
		}
	}
	cl := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DisableKeepAlives: true}}
	errs := make(chan error, 100)
	for i := range 100 {
		go func() {
			res, err := cl.Get([]string{"http://", "https://"}[i%2] + ln.Addr().String())
			if err == nil {
				res.Body.Close()
			}
			errs <- err
		}()
	}
	for range 100 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

func TestCleanWhenDiskAlmostFull(t *testing.T) {
	fresh(t)
	keepDaysV.Store(30)
	capGBV.Store(100)
	free := int64(3<<29 - 1500)
	freeSpace = func(string) (int64, int64) { return free, 1 << 40 }
	defer func() { freeSpace = diskFree }()
	d := filepath.Join(recRoot(), "c1")
	os.MkdirAll(d, 0700)
	put := func(name string, age time.Duration) string {
		p := filepath.Join(d, name)
		os.WriteFile(p, make([]byte, 1000), 0600)
		os.Chtimes(p, time.Now().Add(-age), time.Now().Add(-age))
		return p
	}
	a, b, c := put("20260101-000000.mp4", 72*time.Hour), put("20260102-000000.mp4", 50*time.Hour), put("20260103-000000.mp4", 48*time.Hour)
	today, other := put("20260104-000000.mp4", time.Hour), put("wedding.mp4", 90*24*time.Hour)
	has := func(p string) bool { _, err := os.Stat(p); return err == nil }
	clean()
	if has(a) || has(b) || !has(c) || !has(today) || !has(other) {
		t.Fatal("ต้องลบเก่าสุดเท่าที่จำเป็น", has(a), has(b), has(c), has(today), has(other))
	}
	free = 1 << 20
	clean()
	if has(c) || !has(today) || !has(other) {
		t.Fatal("ต้องเก็บ 24 ชั่วโมงล่าสุดและไฟล์ของผู้ใช้", has(c), has(today), has(other))
	}
}
