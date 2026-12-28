package main

import (
	"archive/zip"
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fresh(t *testing.T) {
	t.Helper()
	dir = t.TempDir()
	db = DB{}
	clear(sessions)
	clear(fails)
	clear(lockT)
	clear(down)
	clear(missed)
	applySettings()
}

func local(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, "http://localhost:8080"+path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:5555"
	if method == "POST" {
		r.Header.Set("Content-Type", "application/json")
	}
	return r
}

func TestSaveAndRecover(t *testing.T) {
	fresh(t)
	db.Users = []User{{Name: "a", Role: "admin"}}
	db.Cameras = []Camera{{ID: "c1", Name: "หน้าบ้าน"}}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	if err := dailyBackup(true); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "data.json"), []byte(`{"Users":[{"Na`), 0600) // ไฟดับกลางคัน
	db = DB{}
	if err := loadDB(); err != nil {
		t.Fatal(err)
	}
	if len(db.Cameras) != 1 || db.Cameras[0].Name != "หน้าบ้าน" {
		t.Fatalf("กู้คืนไม่ครบ: %+v", db)
	}
	if len(globs(filepath.Join(dir, "data.json.corrupt-*"))) != 1 {
		t.Fatal("ต้องเก็บไฟล์เสียไว้")
	}
	if d, err := readDB(filepath.Join(dir, "data.json")); err != nil || len(d.Users) != 1 {
		t.Fatal("data.json ต้องใช้ได้หลังกู้คืน", err)
	}
	os.RemoveAll(filepath.Join(dir, "backups"))
	os.WriteFile(filepath.Join(dir, "data.json"), []byte(`{`), 0600)
	if loadDB() == nil {
		t.Fatal("ไม่มีไฟล์สำรองต้องแจ้งผิดพลาด ห้ามเริ่มใหม่เงียบๆ")
	}
}

func TestCanSee(t *testing.T) {
	c := Camera{ID: "c1", Group: "A"}
	for i, x := range []struct {
		u    *User
		want bool
	}{{nil, false}, {&User{Role: "viewer"}, true}, {&User{Role: "viewer", Groups: []string{"B"}}, false},
		{&User{Role: "viewer", Groups: []string{"A"}}, true}, {&User{Role: "viewer", Cams: []string{"c1"}}, true},
		{&User{Role: "admin", Groups: []string{"B"}}, true}} {
		if canSee(x.u, c) != x.want {
			t.Error(i)
		}
	}
}

func TestSessionIsCopy(t *testing.T) {
	fresh(t)
	db.Users = []User{{Name: "v", Role: "viewer"}, {Name: "a", Role: "admin"}}
	sessions["t"] = sess{"v", time.Now().Add(time.Hour)}
	r := local("GET", "/", "")
	r.AddCookie(&http.Cookie{Name: "s", Value: "t"})
	u := session(r)
	db.Users = append(db.Users[:0], db.Users[1:]...) // ลบผู้ชมระหว่างคำขอ
	if u.Role != "viewer" {
		t.Fatal("ผู้ชมได้สิทธิ์ของคนอื่น:", u.Role)
	}
}

func TestLogin(t *testing.T) {
	fresh(t)
	do := func(r *http.Request) *httptest.ResponseRecorder { w := httptest.NewRecorder(); api(w, r); return w }
	far := local("POST", "/app/login", `{"name":"x","password":"abcdefgh12345"}`)
	far.RemoteAddr = "192.168.1.9:1"
	if w := do(far); w.Code != 403 {
		t.Fatal("ตั้งค่าครั้งแรกจากเครื่องอื่นต้องไม่ได้", w.Code)
	}
	rebind := local("POST", "/app/login", `{"name":"x","password":"abcdefgh12345"}`)
	rebind.Host = "evil.example"
	if w := do(rebind); w.Code != 403 {
		t.Fatal("DNS rebinding", w.Code)
	}
	if w := do(local("POST", "/app/login", `{"name":"admin","password":"abcdefgh12345"}`)); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	for i := range 6 {
		want := 401
		if i == 5 {
			want = 429
		}
		if w := do(local("POST", "/app/login", `{"name":"admin","password":"no"}`)); w.Code != want {
			t.Fatal(i, w.Code)
		}
	}
}

func TestChangeURL(t *testing.T) {
	for _, x := range [][5]string{
		{"rtsp://u:p%40@1.1.1.1:554/a?b=1", "2.2.2.2", "", "", "rtsp://u:p%40@2.2.2.2:554/a?b=1"},
		{"rtsp://u:p@1.1.1.1/a", "", "", "n/w", "rtsp://u:n%2Fw@1.1.1.1/a"},
		{"rtsp://1.1.1.1/a", "", "", "", "rtsp://1.1.1.1/a"},
		{"rtsp://1.1.1.1/a", "", "u", "p", "rtsp://u:p@1.1.1.1/a"},
	} {
		if got, err := changeURL(x[0], x[1], x[2], x[3]); err != nil || got != x[4] {
			t.Error(got, err)
		}
	}
}

func TestEditCameraUpdatesHD(t *testing.T) {
	fresh(t)
	db.Users = []User{{Name: "a", Role: "admin"}}
	sessions["t"] = sess{"a", time.Now().Add(time.Hour)}
	db.Cameras = []Camera{{ID: "c1", Name: "x", URL: "rtsp://u:p@1.1.1.1:554/s", HD: "rtsp://u:p@1.1.1.1:554/m"}}
	r := local("POST", "/app/admin", `{"action":"editCamera","id":"c1","ip":"2.2.2.2","password":"q","camera":{"name":"x"}}`)
	r.AddCookie(&http.Cookie{Name: "s", Value: "t"})
	w := httptest.NewRecorder()
	api(w, r)
	if c := db.Cameras[0]; w.Code != 200 || c.HD != "rtsp://u:q@2.2.2.2:554/m" || c.URL != "rtsp://u:q@2.2.2.2:554/s" {
		t.Fatal(w.Code, c)
	}
}

func TestCleanKeepsOtherVideos(t *testing.T) {
	fresh(t)
	old := time.Now().Add(-30 * 24 * time.Hour)
	mk := func(p string, m time.Time) string {
		p = filepath.Join(recRoot(), p)
		os.MkdirAll(filepath.Dir(p), 0700)
		os.WriteFile(p, []byte("x"), 0600)
		os.Chtimes(p, m, m)
		return p
	}
	rec, mine, now := mk("c1a/20200101-000000.mp4", old), mk("Holiday/trip.mp4", old), mk("c1a/20990101-000000.mp4", time.Now())
	clean()
	if _, err := os.Stat(rec); err == nil {
		t.Error("ไฟล์บันทึกเก่าต้องถูกลบ")
	}
	for _, p := range []string{mine, now} {
		if _, err := os.Stat(p); err != nil {
			t.Error("ลบไฟล์ที่ไม่ควรลบ", p)
		}
	}
}

func TestOfflineNeedsTwoMisses(t *testing.T) {
	fresh(t)
	c := Camera{ID: "c1", Name: "x", URL: "rtsp://1.1.1.1/a"}
	db.Cameras = []Camera{c}
	pinged([]Camera{c}, false)
	if down["c1"] {
		t.Fatal("พลาดครั้งเดียวยังไม่ถือว่าหลุด")
	}
	pinged([]Camera{c}, false)
	if !down["c1"] || len(db.Outages) != 1 {
		t.Fatal("ต้องหลุด")
	}
	pinged([]Camera{c}, true)
	if down["c1"] || db.Outages[0].To == "" {
		t.Fatal("ต้องกลับมา")
	}
	pinged([]Camera{{ID: "gone"}}, false)
	pinged([]Camera{{ID: "gone"}}, false)
	if len(db.Outages) != 1 {
		t.Fatal("กล้องที่ลบแล้วต้องไม่ถูกบันทึกว่าหลุด")
	}
}

func TestNewer(t *testing.T) {
	for _, x := range []struct {
		a, b string
		want bool
	}{{"1.10.0", "1.9.1", true}, {"v1.9.2", "1.9.1", true}, {"1.9.1", "1.9.1", false}, {"1.9", "1.9.0", false}, {"1.8.9", "1.9.1", false}, {"x", "1.0", false}, {"1.0-beta", "0.9", false}} {
		if newer(x.a, x.b) != x.want {
			t.Error(x)
		}
	}
}

func TestGoodTime(t *testing.T) {
	noon := time.Date(2026, 1, 2, 12, 0, 0, 0, time.Local)
	if !goodTime(noon, 0, noon) || goodTime(noon, 1, noon) || !goodTime(noon.Add(-8*time.Hour), 1, noon) || !goodTime(noon, 1, noon.Add(-25*time.Hour)) {
		t.Fatal()
	}
}

func TestDownloadChecks(t *testing.T) {
	fresh(t)
	var z bytes.Buffer
	zw := zip.NewWriter(&z)
	for _, n := range []string{"camview-setup/README.txt", "../../evil.txt", "camview-setup/data.json"} {
		f, _ := zw.Create(n)
		f.Write([]byte("hi"))
	}
	zw.Close()
	sum := sha256.Sum256(z.Bytes())
	good := hex.EncodeToString(sum[:])
	line := good
	mux := http.NewServeMux()
	s := httptest.NewServer(mux)
	defer s.Close()
	updateAPI, updateWeb, updateRepo = s.URL, s.URL, "o/r"
	defer func() { updateAPI, updateWeb, updateRepo = "https://api.github.com", "https://github.com", "" }()
	base := s.URL + "/o/r/releases/download/v9.0.0/"
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		a := []map[string]string{{"name": assetName(), "browser_download_url": base + assetName()}, {"name": "SHA256SUMS", "browser_download_url": base + "SHA256SUMS"}}
		json.NewEncoder(w).Encode(map[string]any{"tag_name": "v9.0.0", "body": "x", "assets": a})
	})
	mux.HandleFunc("/o/r/releases/download/v9.0.0/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "SHA256SUMS") {
			fmt.Fprintf(w, "%s  %s\n", line, assetName())
			return
		}
		w.Write(z.Bytes())
	})
	r, err := checkUpdate()
	if err != nil || r == nil || r.Version != "9.0.0" {
		t.Fatal(r, err)
	}
	line = strings.Repeat("0", 64)
	if err := download(r); err == nil || !strings.Contains(err.Error(), "ค่าตรวจสอบ") {
		t.Fatal("ต้องปฏิเสธไฟล์ที่ไม่ตรง", err)
	}
	line = good
	if err := download(r); err == nil { // ไม่มี exe ในชุด ต้องไม่ติดตั้ง
		t.Fatal("ต้องปฏิเสธชุดที่ไม่มีโปรแกรม")
	}
	l, _ := os.ReadDir(filepath.Join(updateDir(), "new"))
	if len(l) != 1 || l[0].Name() != "README.txt" {
		t.Fatal("แตกไฟล์นอกรายการ", l)
	}
	updateWeb = "https://elsewhere"
	if _, err := fetchLatest(); err == nil {
		t.Fatal("ต้องไม่รับลิงก์นอก repo")
	}
}

func asAdmin(r *http.Request) *http.Request {
	db.Users = []User{{Name: "a", Role: "admin"}}
	sessions["t"] = sess{"a", time.Now().Add(time.Hour)}
	r.AddCookie(&http.Cookie{Name: "s", Value: "t"})
	return r
}

// go2rtc รันโปรแกรมในเครื่องได้ผ่าน exec: ทุกช่องที่รับที่อยู่กล้องต้องปฏิเสธ
func TestRejectsExecURL(t *testing.T) {
	for _, c := range []string{`"url":"exec:calc"`, `"url":"rtsp://1.1.1.1/a","hd":"exec:calc"`, `"url":"rtsp:exec"`} {
		fresh(t)
		w := httptest.NewRecorder()
		api(w, asAdmin(local("POST", "/app/admin", `{"action":"addCamera","camera":{"name":"x",`+c+`}}`)))
		if w.Code == 200 || len(db.Cameras) != 0 {
			t.Fatal(c, w.Code)
		}
	}
}

func TestDetectNeedsAdmin(t *testing.T) {
	fresh(t)
	db.Users = []User{{Name: "a", Role: "admin"}}
	w := httptest.NewRecorder()
	detectH(w, local("POST", "/app/detect", `{"ip":"127.0.0.1"}`))
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

// รหัสผิดต้องหยุดทันที ไม่ไล่ลองทุกยี่ห้อ เพราะกล้องบางรุ่นล็อกเมื่อผิดหลายครั้ง
func TestDetectStopsOnWrongPassword(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var tries atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				b := make([]byte, 4096)
				for {
					n, err := c.Read(b)
					if err != nil {
						return
					}
					if strings.Contains(string(b[:n]), "Authorization:") {
						tries.Add(1)
					}
					io.WriteString(c, "RTSP/1.0 401 Unauthorized\r\nCSeq: 1\r\nWWW-Authenticate: Basic realm=\"x\"\r\n\r\n")
				}
			}()
		}
	}()
	w, r := onvifPorts, rtspPorts
	onvifPorts, rtspPorts = nil, []int{l.Addr().(*net.TCPAddr).Port}
	defer func() { onvifPorts, rtspPorts = w, r }()
	if _, err := detect("127.0.0.1", "admin", "bad", ""); err == nil || err.Error() != errPw || tries.Load() > 1 {
		t.Fatal(err, tries.Load())
	}
}

// ผู้ชมที่ไม่มีสิทธิ์ในเครื่องบันทึก ต้องไม่เห็นหมุดหรือชื่อของเครื่องนั้น
func TestRecorderPinAccess(t *testing.T) {
	fresh(t)
	db.Recorders = []Recorder{{ID: "r1", Name: "A"}}
	db.Cameras = []Camera{{ID: "c1", Group: "A", NVR: "r1"}, {ID: "c2", Group: "B"}}
	in, out := &User{Role: "viewer", Groups: []string{"A"}}, &User{Role: "viewer", Groups: []string{"B"}}
	if !seesPin(in, "r1") || seesPin(out, "r1") || seesPin(in, "c2") || !seesPin(out, "c2") || seesPin(in, "") {
		t.Fatal("สิทธิ์หมุดผิด")
	}
}

func TestQuitAdminOnly(t *testing.T) {
	fresh(t)
	db.Users = []User{{Name: "a", Role: "admin"}}
	w := httptest.NewRecorder()
	quitH(w, local("POST", "/app/quit", `{}`)) // เครื่องหลักที่ไม่ได้ล็อกอิน
	r := asAdmin(local("POST", "/app/quit", `{}`))
	r.Header.Set("Content-Type", "text/plain")
	w2 := httptest.NewRecorder()
	quitH(w2, r)
	upMu.Lock()
	w3 := httptest.NewRecorder()
	quitH(w3, asAdmin(local("POST", "/app/quit", `{}`)))
	upMu.Unlock()
	if w.Code != 403 || w2.Code != 403 || w3.Code != 409 {
		t.Fatal(w.Code, w2.Code, w3.Code)
	}
}

func TestPerDay(t *testing.T) {
	d := t.TempDir()
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	add := func(at time.Time, secs, size int) {
		p := filepath.Join(d, at.Format("20060102-150405")+".mp4")
		os.WriteFile(p, make([]byte, size), 0600)
		end := at.Add(time.Duration(secs) * time.Second)
		os.Chtimes(p, end, end)
	}
	add(at, 300, 3000)
	add(at.Add(5*time.Minute), 300, 3000)
	add(at.Add(-48*time.Hour), 90000, 999999) // ไฟล์ที่คัดลอกมา เวลาไม่ตรง ต้องไม่นับ
	l := []os.FileInfo{}
	es, _ := os.ReadDir(d)
	for _, e := range es {
		i, _ := e.Info()
		l = append(l, i)
	}
	if n := perDay(l); n != 864000 {
		t.Fatal(n)
	}
	if perDay(nil) != 0 {
		t.Fatal("ไม่มีไฟล์ต้องได้ 0")
	}
}

// fakeNVR จำลองเครื่องบันทึกทั้งสองยี่ห้อ (admin/pw) คืนจำนวนครั้งที่รหัสผิด
func fakeNVR(t *testing.T) *atomic.Int32 {
	bad := &atomic.Int32{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		md := func(s string) string { return fmt.Sprintf("%x", md5.Sum([]byte(s))) }
		h := r.Header.Get("Authorization")
		get := func(k string) string {
			_, v, _ := strings.Cut(h, k+`="`)
			v, _, _ = strings.Cut(v, `"`)
			return v
		}
		if h == "" || get("response") != md(md("admin:R:pw")+":N:00000001:"+get("cnonce")+":auth:"+md(r.Method+":"+r.URL.RequestURI())) {
			if h != "" {
				bad.Add(1)
			}
			w.Header().Add("Www-Authenticate", `Basic realm="R"`)
			w.Header().Add("Www-Authenticate", `Digest realm="R", nonce="N", qop="auth"`)
			w.WriteHeader(401)
			return
		}
		b, _ := io.ReadAll(r.Body)
		switch q := r.URL.Query(); {
		case strings.Contains(string(b), "<trackID>201</trackID>") && strings.Contains(string(b), "<searchResultPostion>0<"):
			io.WriteString(w, `<CMSearchResult><responseStatusStrg>MORE</responseStatusStrg><timeSpan><startTime>2026-12-26T23:50:00Z</startTime><endTime>2026-12-27T01:00:00Z</endTime></timeSpan><timeSpan>
				<startTime>2026-12-27T01:00:01Z</startTime><endTime>2026-12-27T02:00:00Z</endTime></timeSpan></CMSearchResult>`)
		case strings.Contains(string(b), "<searchResultPostion>2<"):
			io.WriteString(w, `<CMSearchResult><responseStatusStrg>OK</responseStatusStrg><timeSpan><startTime>2026-12-27T10:00:00+07:00</startTime><endTime>2026-12-28T00:10:00+07:00</endTime></timeSpan></CMSearchResult>`)
		case q.Get("action") == "factory.create":
			io.WriteString(w, "result=77\r\n")
		case q.Get("action") == "findFile" && q.Get("object") == "77" && q.Get("condition.Channel") == "2" && q.Get("condition.StartTime") == "2026-12-27 00:00:00":
			io.WriteString(w, "OK\r\n")
		case q.Get("action") == "findFile":
			w.WriteHeader(400)
		case q.Get("action") == "findNextFile":
			io.WriteString(w, "found=2\r\nitems[0].Channel=1\r\nitems[0].EndTime=2026-12-27 09:00:00\r\nitems[0].StartTime=2026-12-27 08:00:00\r\nitems[1].StartTime=2026-12-27 12:00:00\r\nitems[1].EndTime=2026-12-27 12:30:00\r\n")
		}
	}))
	t.Cleanup(s.Close)
	_, nvrPort, _ = net.SplitHostPort(s.Listener.Addr().String())
	t.Cleanup(func() { nvrPort = "80"; nvrDays.Clear() })
	return bad
}

func TestRecorderDay(t *testing.T) {
	bad := fakeNVR(t)
	day := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	r := Recorder{ID: "r1", Brand: "hik", IP: "127.0.0.1", User: "admin", Pass: "pw"}
	if l := nvrDay(r, 2, day); l.err != "" || fmt.Sprint(l.segs) != "[[0 7200] [36000 86399]]" {
		t.Fatal(l)
	}
	r.ID, r.Brand = "r2", "dahua"
	if l := nvrDay(r, 2, day); l.err != "" || fmt.Sprint(l.segs) != "[[28800 32400] [43200 45000]]" {
		t.Fatal(l)
	}
	if l := nvrDay(r, 3, day); l.err != "" || len(l.segs) != 0 {
		t.Fatal("ไม่มีไฟล์ต้องไม่ใช่ข้อผิดพลาด", l)
	}
	r.Pass = "wrong"
	for ch := 1; ch < 6; ch++ {
		if l := nvrDay(r, ch, day); l.err != errNvrPw {
			t.Fatal(l)
		}
	}
	if bad.Load() != 1 {
		t.Fatal("ลองรหัสผิดซ้ำ", bad.Load())
	}
}

func TestPlaybackURL(t *testing.T) {
	a := time.Date(2026, 12, 27, 8, 5, 0, 0, time.UTC)
	r := Recorder{Brand: "dahua", IP: "10.0.0.5", User: "admin", Pass: "a#b/c"}
	if u := pbURL(r, 3, a, a.Add(time.Hour)); u != "rtsp://admin:a%23b%2Fc@10.0.0.5:554/cam/playback?channel=3&subtype=0&starttime=2026_12_27_08_05_00&endtime=2026_12_27_09_05_00" {
		t.Fatal(u)
	}
	r.Brand = "hik"
	if u := pbURL(r, 12, a, a.Add(time.Hour)); !strings.HasSuffix(u, "/Streaming/tracks/1201?starttime=20261227T080500Z&endtime=20261227T090500Z") {
		t.Fatal(u)
	}
}

func TestPlaybackAccess(t *testing.T) {
	fresh(t)
	db.Recorders = []Recorder{{ID: "r1", Name: "A", Brand: "hik", IP: "127.0.0.1"}}
	db.Cameras = []Camera{{ID: "c1", Group: "A", NVR: "r1", Ch: 1}, {ID: "c2", Group: "B"}}
	check := func(u *User, id string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		if _, _, ok := nvrCam(w, u, id); ok != (want == 200) || w.Code != want {
			t.Fatal(id, w.Code)
		}
	}
	check(nil, "c1", 403)
	check(&User{Name: "v", Role: "viewer"}, "c1", 403)
	check(&User{Name: "o", Role: "operator", Groups: []string{"B"}}, "c1", 403)
	check(&User{Name: "o", Role: "operator", Groups: []string{"A"}}, "c1", 200)
	check(&User{Name: "a", Role: "admin"}, "c2", 400)
	mu.Lock()
	playbacks["p1"] = playback{url: "rtsp://x", cam: "c1", user: "a"}
	startEngine()
	mu.Unlock()
	if engineStreams()["p1"] == "" || takePlayback("p1", &User{Name: "b", Role: "admin"}).ID != "" || takePlayback("p1", &User{Name: "a", Role: "admin"}).ID != "c1" || takePlayback("p1", &User{Name: "a", Role: "admin"}).ID != "" {
		t.Fatal("สตรีมชั่วคราวต้องใช้ได้ครั้งเดียวและเฉพาะคนที่ขอ")
	}
	endPlayback("p1")
	if engineStreams()["p1"] != "" {
		t.Fatal("ปิดแล้วต้องลบสตรีม")
	}
}
