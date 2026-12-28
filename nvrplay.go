package main

import (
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

// ดูย้อนหลังจากดิสก์ของเครื่องบันทึก (DVR/NVR)
//   /app/nvr      รายการช่วงเวลาที่มีวิดีโอในหนึ่งวัน (วินาทีของวัน ตามนาฬิกาเครื่องบันทึก)
//   /app/nvrplay  เปิดช่วงที่เลือก ได้ชื่อสตรีมชั่วคราวที่ใช้กับ /api/ws ได้ครั้งเดียว ปิดภาพแล้วสตรีมถูกลบเอง

type playback struct {
	url, cam, user string
	used           bool
}

const maxPlaybacks = 8 // เครื่องบันทึกเปิดย้อนหลังพร้อมกันได้จำกัด

var (
	playbacks = map[string]playback{} // ถือ mu
	nvrPort   = "80"
	nvrDays   sync.Map // กันถามเครื่องบันทึกซ้ำถี่ๆ โดยเฉพาะตอนรหัสผิด
	nvrOK     sync.Map
)

type nvrList struct {
	t    time.Time
	segs [][2]int
	err  string
}

const (
	errNvrPw   = "ชื่อผู้ใช้หรือรหัสผ่านของเครื่องบันทึกไม่ถูกต้อง"
	errNvrList = "เครื่องบันทึกไม่ส่งรายการวิดีโอให้โปรแกรมอื่น"
	errNvrNo   = "เครื่องบันทึกไม่เปิดวิดีโอช่วงนี้ให้"
	errNvrBusy = "มีคนดูย้อนหลังจากเครื่องบันทึกหลายคนแล้ว รอสักครู่แล้วลองใหม่"
	errNvrNet  = "ติดต่อเครื่องบันทึกไม่ได้"
)

func recorderOf(c Camera) (r Recorder) {
	mu.Lock()
	defer mu.Unlock()
	for _, x := range db.Recorders {
		if c.NVR != "" && x.ID == c.NVR {
			r = x
		}
	}
	return
}

func pbURL(r Recorder, ch int, from, to time.Time) string {
	path := fmt.Sprintf("/Streaming/tracks/%d01?starttime=%sZ&endtime=%sZ", ch, from.Format("20060102T150405"), to.Format("20060102T150405"))
	if r.Brand == "dahua" {
		path = fmt.Sprintf("/cam/playback?channel=%d&subtype=0&starttime=%s&endtime=%s", ch, from.Format("2006_01_02_15_04_05"), to.Format("2006_01_02_15_04_05"))
	}
	u := url.URL{Scheme: "rtsp", User: url.UserPassword(r.User, r.Pass), Host: net.JoinHostPort(r.IP, "554")}
	return u.String() + path
}

// addSeg เพิ่มช่วงเวลา (เวลา 19 ตัวแรก ไม่สนเขตเวลา เพราะเครื่องบันทึกส่งเวลาท้องถิ่นของตัวเอง) โดยตัดให้อยู่ในวันที่ถาม
func addSeg(l [][2]int, day time.Time, a, b string) [][2]int {
	at := func(s string) (int, bool) {
		if len(s) < 19 {
			return 0, false
		}
		t, err := time.Parse("2006-01-02 15:04:05", s[:10]+" "+s[11:19])
		return int(t.Sub(day).Seconds()), err == nil
	}
	x, ok1 := at(a)
	y, ok2 := at(b)
	if x, y = max(x, 0), min(y, 86399); ok1 && ok2 && y > x {
		l = append(l, [2]int{x, y})
	}
	return l
}

// joinSegs เรียงและรวมไฟล์ที่ต่อเนื่องกันเป็นช่วงเดียว
func joinSegs(l [][2]int) [][2]int {
	slices.SortFunc(l, func(a, b [2]int) int { return a[0] - b[0] })
	out := [][2]int{}
	for _, s := range l {
		if n := len(out); n > 0 && s[0] <= out[n-1][1]+3 {
			out[n-1][1] = max(out[n-1][1], s[1])
		} else {
			out = append(out, s)
		}
	}
	return out
}

var (
	hikItem = regexp.MustCompile(`(?s)<startTime>([^<]+)</startTime>\s*<endTime>([^<]+)</endTime>`)
	dahItem = regexp.MustCompile(`(?m)^items\[(\d+)\]\.(StartTime|EndTime)=([^\r\n]+)`)
)

func hikDay(r Recorder, ch int, day time.Time) (l [][2]int, err error) {
	d, until, id := day.Format("2006-01-02"), time.Now().Add(20*time.Second), rnd(16)
	for pos := 0; pos < 4000 && time.Now().Before(until); {
		body := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?><CMSearchDescription><searchID>%s-%s-%s-%s-%s</searchID><trackList><trackID>%d01</trackID></trackList><timeSpanList><timeSpan><startTime>%sT00:00:00Z</startTime><endTime>%sT23:59:59Z</endTime></timeSpan></timeSpanList><maxResults>40</maxResults><searchResultPostion>%d</searchResultPostion><metadataList><metadataDescriptor>//recordType.meta.std-cgi.com</metadataDescriptor></metadataList></CMSearchDescription>`,
			id[:8], id[8:12], id[12:16], id[16:20], id[20:32], ch, d, d, pos)
		s, err := digest(r.User, r.Pass, "POST", "http://"+net.JoinHostPort(r.IP, nvrPort)+"/ISAPI/ContentMgmt/search", body)
		if err != nil {
			return nil, err
		}
		if !strings.Contains(s, "CMSearchResult") {
			return nil, fmt.Errorf(errNvrList)
		}
		m := hikItem.FindAllStringSubmatch(s, -1)
		for _, x := range m {
			l = addSeg(l, day, x[1], x[2])
		}
		if pos += len(m); len(m) == 0 || tagOf(s, "responseStatusStrg") != "MORE" {
			break
		}
	}
	return l, nil
}

func dahuaDay(r Recorder, ch int, day time.Time) (l [][2]int, err error) {
	d, until := day.Format("2006-01-02"), time.Now().Add(20*time.Second)
	call := func(q string) (string, error) {
		return digest(r.User, r.Pass, "GET", "http://"+net.JoinHostPort(r.IP, nvrPort)+"/cgi-bin/mediaFileFind.cgi?action="+q, "")
	}
	s, err := call("factory.create")
	if err != nil {
		return nil, err
	}
	m := regexp.MustCompile(`result=(\d+)`).FindStringSubmatch(s)
	if m == nil {
		return nil, fmt.Errorf(errNvrList)
	}
	defer func() { call("close&object=" + m[1]); call("destroy&object=" + m[1]) }()
	if _, err := call(fmt.Sprintf("findFile&object=%s&condition.Channel=%d&condition.StartTime=%s%%2000:00:00&condition.EndTime=%s%%2023:59:59&condition.Types[0]=dav", m[1], ch, d, d)); err != nil {
		if err.Error() == "กล้องตอบ 400" { // Dahua ตอบแบบนี้เมื่อไม่มีไฟล์ในช่วงที่ถาม
			return nil, nil
		}
		return nil, err
	}
	for time.Now().Before(until) && len(l) < 6000 {
		s, err := call("findNextFile&object=" + m[1] + "&count=100")
		if err != nil {
			break
		}
		start, end := map[string]string{}, map[string]string{}
		for _, x := range dahItem.FindAllStringSubmatch(s, -1) {
			if x[2] == "StartTime" {
				start[x[1]] = x[3]
			} else {
				end[x[1]] = x[3]
			}
		}
		for k, a := range start {
			l = addSeg(l, day, a, end[k])
		}
		if len(start) < 100 {
			break
		}
	}
	return l, nil
}

func nvrDay(r Recorder, ch int, day time.Time) nvrList {
	who := r.ID + "|" + r.IP + "|" + r.User + "|" + r.Pass
	if v, ok := nvrDays.Load(who); ok && time.Since(v.(nvrList).t) < 10*time.Minute { // รหัสผิด: ไม่ลองซ้ำ เครื่องบันทึกอาจล็อก
		return v.(nvrList)
	}
	key := fmt.Sprintf("%s|%d|%s", who, ch, day.Format("20060102"))
	if v, ok := nvrDays.Load(key); ok && time.Since(v.(nvrList).t) < time.Minute {
		return v.(nvrList)
	}
	find := hikDay
	if r.Brand == "dahua" {
		find = dahuaDay
	}
	l, err := find(r, ch, day)
	res := nvrList{t: time.Now(), segs: joinSegs(l)}
	if err != nil {
		res.err = errNvrList // ไม่ส่งข้อความเดิมต่อ เพราะอาจมีที่อยู่ภายใน
		if err.Error() == "กล้องตอบ 401" {
			res.err = errNvrPw
			nvrDays.Store(who, res)
		} else if _, ok := err.(net.Error); ok {
			res.err = errNvrNet
		}
	}
	nvrDays.Store(key, res)
	return res
}

func purgeNvr() {
	for _, m := range []*sync.Map{&nvrDays, &nvrOK} {
		m.Range(func(k, v any) bool {
			t, ok := v.(time.Time)
			if !ok {
				t = v.(nvrList).t
			}
			if time.Since(t) > 10*time.Minute {
				m.Delete(k)
			}
			return true
		})
	}
}

// nvrCam ตรวจสิทธิ์ดูย้อนหลังของช่องเครื่องบันทึก
func nvrCam(w http.ResponseWriter, u *User, id string) (c Camera, r Recorder, ok bool) {
	c = camByID(id)
	if u == nil || u.Role == "viewer" || !canSee(u, c) {
		http.Error(w, "ไม่มีสิทธิ์ดูย้อนหลัง", 403)
		return
	}
	if r = recorderOf(c); r.ID == "" {
		http.Error(w, "กล้องนี้ไม่ได้มาจากเครื่องบันทึก", 400)
		return
	}
	return c, r, true
}

func nvrH(w http.ResponseWriter, r *http.Request) {
	c, rec, ok := nvrCam(w, current(r), r.URL.Query().Get("id"))
	if !ok {
		return
	}
	day, err := time.Parse("20060102", r.URL.Query().Get("day"))
	if err != nil {
		http.Error(w, "คำขอไม่ถูกต้อง", 400)
		return
	}
	l := nvrDay(rec, c.Ch, day)
	reply(w, map[string]any{"segs": l.segs, "err": l.err})
}

func nvrPlayH(w http.ResponseWriter, r *http.Request) {
	var q struct {
		ID, Day  string
		From, To int
	}
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&q) != nil {
		http.Error(w, "คำขอไม่ถูกต้อง", 400)
		return
	}
	u := current(r)
	c, rec, ok := nvrCam(w, u, q.ID)
	if !ok {
		return
	}
	day, err := time.Parse("20060102", q.Day)
	if err != nil || q.From < 0 || q.To > 86399 || q.From >= q.To {
		http.Error(w, "คำขอไม่ถูกต้อง", 400)
		return
	}
	src := pbURL(rec, c.Ch, day.Add(time.Duration(q.From)*time.Second), day.Add(time.Duration(q.To)*time.Second))
	h265 := false
	key := c.ID + "|" + rec.IP + "|" + rec.User + "|" + rec.Pass
	if _, ok := nvrOK.Load(key); !ok { // ครั้งแรกของช่องนี้: ลองเปิดเองก่อน จะได้บอกสาเหตุได้ชัด
		code, sdp, err := rtspDescribe(src)
		switch {
		case err != nil:
			http.Error(w, errNvrNet, 502)
			return
		case code == 401:
			http.Error(w, errNvrPw, 502)
			return
		case code != 200:
			http.Error(w, errNvrNo+" ("+strconv.Itoa(code)+")", 502)
			return
		}
		if h265 = strings.Contains(sdp, "H265") || strings.Contains(sdp, "HEVC"); !h265 {
			nvrOK.Store(key, time.Now())
		}
	}
	id := "p" + rnd(8)
	mu.Lock()
	if len(playbacks) >= maxPlaybacks {
		mu.Unlock()
		http.Error(w, errNvrBusy, 429)
		return
	}
	playbacks[id] = playback{url: src + "#backchannel=0", cam: c.ID, user: u.Name}
	startEngine()
	mu.Unlock()
	time.AfterFunc(30*time.Second, func() { // ขอแล้วไม่เปิด
		mu.Lock()
		p, ok := playbacks[id]
		mu.Unlock()
		if ok && !p.used {
			endPlayback(id)
		}
	})
	auditOnce(r, u, "playback", c.Name+" "+q.Day)
	reply(w, map[string]any{"src": id, "h265": h265})
}

// takePlayback คืนกล้องของสตรีมชั่วคราว ใช้ได้ครั้งเดียวและเฉพาะคนที่ขอ
// (ถ้าต่อซ้ำได้ ภาพจะเริ่มใหม่จากต้นช่วงโดยหน้าเว็บไม่รู้)
func takePlayback(id string, u *User) Camera {
	mu.Lock()
	defer mu.Unlock()
	p, ok := playbacks[id]
	if !ok || p.used || p.user != u.Name || u.Role == "viewer" {
		return Camera{}
	}
	p.used = true
	playbacks[id] = p
	time.AfterFunc(8*time.Second, func() { sealPlayback(id) })
	return findCam(p.cam)
}

// sealPlayback เปลี่ยนต้นทางหลังภาพขึ้นแล้ว: ถ้าสายหลุด go2rtc จะต่อที่อยู่เดิมซึ่งเริ่มจากต้นช่วง
// ทำให้เวลาบนจอไม่ตรงกับภาพ จึงให้ต่อไม่ได้ แล้วหน้าเว็บขอใหม่จากเวลาที่ดูค้างไว้
func sealPlayback(id string) {
	mu.Lock()
	defer mu.Unlock()
	if p, ok := playbacks[id]; ok {
		p.url = "rtsp://127.0.0.1:1/ended"
		playbacks[id] = p
		startEngine()
	}
}

func endPlayback(id string) {
	mu.Lock()
	defer mu.Unlock()
	if _, ok := playbacks[id]; ok {
		delete(playbacks, id)
		startEngine()
	}
}
