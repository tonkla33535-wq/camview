package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Detected คือผลตรวจกล้องจาก IP + รหัส พร้อมใช้เพิ่มกล้องได้ทันที
type Detected struct {
	URL, HD, Onvif, Model, Info, Note string
	PTZ                               bool
}

var onvifPorts = []int{80, 2020, 8000, 8080, 8899, 888, 5000}
var rtspPorts = []int{554, 8554, 88}

// เส้นทางสตรีมของยี่ห้อที่พบบ่อย (ภาพเล็ก, ภาพละเอียด) ใช้เมื่อกล้องไม่ตอบ ONVIF
var knownPaths = [][2]string{
	{"/cam/realmonitor?channel=1&subtype=1", "/cam/realmonitor?channel=1&subtype=0"},
	{"/Streaming/Channels/102", "/Streaming/Channels/101"},
	{"/stream2", "/stream1"},
	{"/h264Preview_01_sub", "/h264Preview_01_main"},
	{"/media/video2", "/media/video1"},
	{"/axis-media/media.amp?videocodec=h264&resolution=640x360", "/axis-media/media.amp?videocodec=h264"},
	{"/profile2/media.smp", "/profile1/media.smp"},
	{"/live.sdp", ""}, {"/videoSub", "/videoMain"}, {"/H.264", ""},
}

func openPorts(host string, ports []int) []int {
	ok := make([]bool, len(ports))
	var wg sync.WaitGroup
	for i, p := range ports {
		wg.Go(func() {
			if c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(p)), 2500*time.Millisecond); err == nil {
				c.Close()
				ok[i] = true
			}
		})
	}
	wg.Wait()
	out := []int{}
	for i, p := range ports {
		if ok[i] {
			out = append(out, p)
		}
	}
	return out
}

// speaksOnvif ถามเวลากล้อง ซึ่งไม่ต้องใช้รหัส จึงไม่ถูกนับว่าใส่รหัสผิด
func speaksOnvif(addr string) bool {
	msg := `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><GetSystemDateAndTime xmlns="http://www.onvif.org/ver10/device/wsdl"/></s:Body></s:Envelope>`
	res, err := (&http.Client{Timeout: 4 * time.Second}).Post("http://"+addr+"/onvif/device_service", "application/soap+xml", strings.NewReader(msg))
	if err != nil {
		return false
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	return bytes.Contains(b, []byte("SystemDateAndTime"))
}

const (
	errPw   = "ชื่อผู้ใช้หรือรหัสผ่านของกล้องไม่ถูกต้อง"
	err265  = "กล้องส่งภาพแบบ H.265 ซึ่งเบราว์เซอร์เล่นไม่ได้ ให้เปลี่ยนเป็น H.264 ในแอปหรือหน้าตั้งค่าของกล้อง"
	errPath = "ติดต่อกล้องได้ แต่หาสตรีมภาพไม่พบ ให้เลือกยี่ห้อเองในตัวเลือกขั้นสูง"
)

// checkStream เปิดสตรีมจริงหนึ่งครั้ง คืนข้อผิดพลาดที่ต้องหยุดลอง (เช่นรหัสผิด กันกล้องล็อก)
func checkStream(u string) (ok bool, stop error) {
	code, sdp, err := rtspDescribe(u)
	switch {
	case err != nil:
		return false, nil
	case code == 401 || code == 403:
		return false, fmt.Errorf(errPw)
	case code != 200:
		return false, nil
	}
	if strings.Contains(sdp, "H265") || strings.Contains(sdp, "HEVC") {
		return false, fmt.Errorf(err265)
	}
	return true, nil
}

func detect(host, user, pw, onvifPw string) (d Detected, err error) {
	var web, rtsp []int
	var wg sync.WaitGroup
	wg.Go(func() { web = openPorts(host, onvifPorts) })
	wg.Go(func() { rtsp = openPorts(host, rtspPorts) })
	wg.Wait()
	if len(web)+len(rtsp) == 0 {
		return d, fmt.Errorf("ติดต่อ IP นี้ไม่ได้ (IP ผิด กล้องปิด หรืออยู่คนละวงเครือข่าย)")
	}
	if onvifPw == "" {
		onvifPw = pw
	}
	withPw := func(raw string) string {
		x, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		x.User = url.UserPassword(user, pw)
		return x.String()
	}
	for _, p := range web {
		c := Camera{Onvif: net.JoinHostPort(host, strconv.Itoa(p)), User: user, Pass: onvifPw}
		if !speaksOnvif(c.Onvif) {
			continue
		}
		l, err := fetchStreams(c)
		if err != nil {
			if strings.Contains(err.Error(), "NotAuthorized") || strings.Contains(err.Error(), "401") {
				d.Note = "ภาพใช้ได้ แต่รหัส ONVIF ไม่ถูกต้อง จึงยังหมุนกล้องจากโปรแกรมไม่ได้ (Imou ใช้ Safety Code ใต้กล้อง)"
			}
			break
		}
		d.Onvif = c.Onvif
		if info, err := soap(c, "http://"+c.Onvif+"/onvif/device_service", `<GetDeviceInformation xmlns="http://www.onvif.org/ver10/device/wsdl"/>`); err == nil {
			d.Model = strings.TrimSpace(tagOf(info, "Manufacturer") + " " + tagOf(info, "Model"))
		}
		_, perr := ptzSession(c)
		d.PTZ = perr == nil
		has265 := false
		good := []streamItem{}
		for _, s := range l {
			if s.Enc == "H264" {
				good = append(good, s)
			}
			has265 = has265 || s.Enc == "H265"
		}
		if len(good) == 0 {
			if has265 {
				return d, fmt.Errorf(err265)
			}
			break
		}
		slices.SortStableFunc(good, func(a, b streamItem) int { return a.W*a.H - b.W*b.H })
		sub, main := good[len(good)-1], good[len(good)-1]
		for _, s := range good {
			if s.W >= 640 {
				sub = s
				break
			}
		}
		u := withPw(sub.URL)
		ok, stop := checkStream(u)
		if stop != nil {
			return d, stop
		}
		if !ok {
			break
		}
		d.URL, d.Info = u, fmt.Sprintf("%dx%d", main.W, main.H)
		if main.URL != sub.URL {
			d.HD = withPw(main.URL)
		}
		return d, nil
	}
	for _, p := range rtsp {
		base := url.URL{Scheme: "rtsp", User: url.UserPassword(user, pw), Host: net.JoinHostPort(host, strconv.Itoa(p))}
		for _, k := range knownPaths {
			u := base.String() + k[0]
			ok, stop := checkStream(u)
			if stop != nil {
				return d, stop
			}
			if !ok {
				continue
			}
			d.URL = u
			if k[1] != "" {
				if ok, _ := checkStream(base.String() + k[1]); ok {
					d.HD = base.String() + k[1]
				}
			}
			return d, nil
		}
	}
	return d, fmt.Errorf(errPath)
}

func detectH(w http.ResponseWriter, r *http.Request) {
	var q req
	if u := current(r); r.Method != "POST" || u == nil || u.Role != "admin" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&q) != nil {
		http.Error(w, "เฉพาะผู้ดูแล", 403)
		return
	}
	if !hostRx.MatchString(q.IP) {
		http.Error(w, "IP ไม่ถูกต้อง", 400)
		return
	}
	d, err := detect(q.IP, q.Name, q.Password, q.Camera.Pass)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	reply(w, d)
}

// camURL: ที่อยู่สตรีมที่ยอมให้ส่งต่อไปยัง go2rtc (ห้าม exec: ซึ่งสั่งรันโปรแกรมในเครื่องได้)
func camURL(s string) bool {
	x, err := url.Parse(s)
	return err == nil && x.Host != "" && slices.Contains([]string{"rtsp", "rtsps", "http", "https"}, x.Scheme)
}

type clip struct {
	Name string `json:"n"`
	Size int64  `json:"s"`
	End  int64  `json:"e"` // เวลาแก้ไขไฟล์ล่าสุด = เวลาจบคลิป
	Move int    `json:"m"` // จำนวนวินาทีที่มีการเคลื่อนไหว
}

var clipRx = regexp.MustCompile(`^\d{8}-\d{6}\.mp4$`)
