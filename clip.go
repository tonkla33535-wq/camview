package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ตัดช่วงเวลาที่เลือกเป็นไฟล์ MP4 ไฟล์เดียว จากวิดีโอในคอมหรือจากเครื่องบันทึก (ไม่แปลงภาพ คุณภาพเท่าต้นฉบับ)

type clipJob struct {
	user, cam, path, name string
	State                 string // work, done, error
	Pct                   int
	Err, Note, Name, SHA  string
	Size                  int64
	born                  time.Time
	cancel                context.CancelFunc
}

var clipJobs = map[string]*clipJob{} // ถือ mu

const maxClip = 2 * 3600 // วินาที (จากเครื่องบันทึก 30 นาที เพราะใช้เวลาเท่าความยาวจริง)

var badName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

func clipDir() string { return filepath.Join(dir, "clips") }

func dayTime(day time.Time, s int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, s, 0, time.Local)
}

func hms(s int, sep string) string {
	return fmt.Sprintf("%02d%s%02d%s%02d", s/3600, sep, s/60%60, sep, s%60)
}

var errMixed = errors.New("กล้องเปลี่ยนความละเอียดระหว่างช่วงนี้")

// cutFiles รวมไฟล์บันทึกในคอมช่วง from–to คืนเวลาจริงของภาพแรกและจำนวนวินาทีที่ไม่มีวิดีโอ
func cutFiles(ctx context.Context, w *mp4Writer, id string, from, to time.Time, pct func(float64)) (first time.Time, gap float64, err error) {
	es, _ := os.ReadDir(filepath.Join(recRoot(), id))
	at := []time.Time{}
	for _, e := range es {
		if t, err := time.ParseInLocation("20060102-150405", strings.TrimSuffix(e.Name(), ".mp4"), time.Local); err == nil && clipRx.MatchString(e.Name()) && t.Before(to) && t.After(from.Add(-20*time.Minute)) {
			at = append(at, t)
		}
	}
	slices.SortFunc(at, func(a, b time.Time) int { return a.Compare(b) })
	end := from
	one := func(t time.Time) error {
		f, err := os.Open(filepath.Join(recRoot(), id, t.Format("20060102-150405")+".mp4"))
		if err != nil {
			return nil // ถูกลบไปพอดี
		}
		defer f.Close()
		m, err := newMP4(f)
		if err != nil {
			return nil // ไฟล์เสีย ข้าม
		}
		hold := []*frame{} // ตั้งแต่ภาพเต็มล่าสุดก่อนเวลาเริ่ม
		opened, last := false, t
		for ctx.Err() == nil {
			x, err := m.next()
			if err != nil {
				break
			}
			now := t.Add(time.Duration(sec(m.tracks, x) * float64(time.Second)))
			if !now.Before(to) {
				break
			}
			if !opened {
				if m.tracks[x.track].video && x.key {
					hold = hold[:0]
				}
				hold = append(hold, x)
				if len(hold) > 3000 {
					hold = hold[1:]
				}
				if now.Before(from) {
					continue
				}
				same, err := w.part(m)
				if err != nil {
					return err
				}
				if !same {
					return errMixed
				}
				opened = true
				begin := t.Add(time.Duration(sec(m.tracks, hold[0]) * float64(time.Second)))
				if first.IsZero() {
					first = begin
				}
				if d := begin.Sub(end).Seconds(); d > 3 {
					gap += d
				}
				for _, h := range hold {
					if err := w.add(h); err != nil {
						return err
					}
				}
				hold = nil
				continue
			}
			if err := w.add(x); err != nil {
				return err
			}
			last = now
		}
		if opened {
			end = last
			pct(last.Sub(from).Seconds() / to.Sub(from).Seconds())
		}
		return ctx.Err()
	}
	for _, t := range at {
		if err = one(t); err != nil {
			break
		}
	}
	if d := to.Sub(end).Seconds(); d > 3 && err == nil {
		gap += d
	}
	return
}

// cutRecorder ดึงช่วงเวลาจากเครื่องบันทึก (ส่งมาเร็วเท่าเวลาจริง)
func cutRecorder(ctx context.Context, w *mp4Writer, c Camera, rec Recorder, day time.Time, from, to int, pct func(float64)) (first time.Time, gap float64, err error) {
	parts := [][2]int{{from, to}}
	if l := nvrDay(rec, c.Ch, day); l.err == "" {
		parts = parts[:0]
		for _, s := range l.segs {
			if a, b := max(s[0], from), min(s[1], to); b > a {
				parts = append(parts, [2]int{a, b})
			}
		}
	}
	have := 0.0
	one := func(a, b int) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		id := "p" + rnd(8)
		mu.Lock()
		if len(playbacks) >= maxPlaybacks {
			mu.Unlock()
			return errors.New(errNvrBusy)
		}
		playbacks[id] = playback{url: pbURL(rec, c.Ch, day.Add(time.Duration(a)*time.Second), day.Add(time.Duration(b)*time.Second)) + "#backchannel=0", cam: c.ID, used: true}
		startEngine()
		mu.Unlock()
		defer endPlayback(id)
		time.AfterFunc(8*time.Second, func() { sealPlayback(id) })
		stall := time.AfterFunc(20*time.Second, cancel)
		defer stall.Stop()
		r, _ := http.NewRequestWithContext(ctx, "GET", engineAPI+"/stream.mp4?src="+id, nil)
		waitEngine(r, id)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			return errors.New(errNvrNo)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return errors.New(errNvrNo)
		}
		m, err := newMP4(res.Body)
		if err != nil {
			return errors.New(errNvrNo)
		}
		if same, err := w.part(m); err != nil {
			return err
		} else if !same {
			return errMixed
		}
		if first.IsZero() {
			first = dayTime(day, a)
		}
		start := w.seconds()
		for {
			x, err := m.next()
			if err != nil { // เครื่องบันทึกปิดสายหรือเงียบไป: ใช้เท่าที่ได้
				break
			}
			stall.Reset(10 * time.Second)
			if err := w.add(x); err != nil {
				return err
			}
			got := w.seconds() - start
			pct((float64(a-from) + got) / float64(to-from))
			if got >= float64(b-a) {
				break
			}
		}
		have += min(w.seconds()-start, float64(b-a))
		return nil
	}
	for _, p := range parts {
		if err = one(p[0], p[1]); err != nil || ctx.Err() != nil {
			break
		}
	}
	return first, max(0, float64(to-from)-have), err
}

func (j *clipJob) fail(m string) {
	mu.Lock()
	j.State, j.Err = "error", m
	mu.Unlock()
	os.Remove(j.path)
}

func runClip(ctx context.Context, j *clipJob, c Camera, rec Recorder, day time.Time, from, to int) {
	os.MkdirAll(clipDir(), 0700)
	f, err := os.OpenFile(j.path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		j.fail("สร้างไฟล์ไม่ได้ (ดิสก์เต็มหรือไม่มีสิทธิ์เขียน)")
		return
	}
	defer f.Close()
	pct := func(p float64) { mu.Lock(); j.Pct = min(99, max(0, int(p*100))); mu.Unlock() }
	w := newMP4Writer(f)
	var first time.Time
	var gap float64
	if rec.ID != "" {
		first, gap, err = cutRecorder(ctx, w, c, rec, day, from, to, pct)
	} else {
		first, gap, err = cutFiles(ctx, w, c.ID, dayTime(day, from), dayTime(day, to), pct)
	}
	note := ""
	switch {
	case ctx.Err() != nil:
		f.Close()
		j.fail("ยกเลิกแล้ว")
		return
	case err == errMixed && w.seconds() > 0:
		note = "กล้องเปลี่ยนความละเอียดระหว่างช่วงนี้ ไฟล์จึงมีถึงแค่ก่อนเปลี่ยน"
	case err != nil:
		f.Close()
		j.fail(err.Error())
		return
	case gap > 3:
		note = fmt.Sprintf("ช่วงที่เลือกไม่มีวิดีโออยู่ %d วินาที ไฟล์ข้ามช่วงนั้นไป", int(gap+.5))
	}
	if err := w.close(first); err != nil {
		f.Close()
		j.fail(err.Error())
		return
	}
	f.Seek(0, 0)
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		f.Close()
		j.fail("อ่านไฟล์ไม่ได้")
		return
	}
	sum := fmt.Sprintf("%x", h.Sum(nil))
	mu.Lock()
	usedAt.Store(time.Now().Unix()) // ให้เวลากดดาวน์โหลดก่อนอัปเดตโปรแกรม
	j.State, j.Pct, j.Note, j.Size, j.SHA, j.Name = "done", 100, note, n, sum, j.name
	mu.Unlock()
	audit(nil, &User{Name: j.user}, "clip", j.name+" sha256="+sum)
}

// purgeClips ลบไฟล์ที่ตัดไว้เกินหนึ่งชั่วโมง (รวมที่ค้างจากการเปิดครั้งก่อน)
func purgeClips() {
	mu.Lock()
	keep := map[string]bool{}
	for id, j := range clipJobs {
		if time.Since(j.born) > time.Hour && j.State != "work" {
			delete(clipJobs, id)
		} else {
			keep[j.path] = true
		}
	}
	mu.Unlock()
	for _, p := range globs(filepath.Join(clipDir(), "*.mp4")) {
		if !keep[p] {
			os.Remove(p)
		}
	}
}

func clipBusy() bool {
	mu.Lock()
	defer mu.Unlock()
	for _, j := range clipJobs {
		if j.State == "work" {
			return true
		}
	}
	return false
}

func clipH(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	if u == nil || u.Role == "viewer" {
		http.Error(w, "ไม่มีสิทธิ์ดูย้อนหลัง", 403)
		return
	}
	mine := func(id string) (j *clipJob) { // ผู้เรียกถือ mu
		if x := clipJobs[id]; x != nil && x.user == u.Name && canSee(u, findCam(x.cam)) {
			j = x
		}
		return
	}
	if r.Method == "GET" {
		mu.Lock()
		j := mine(r.URL.Query().Get("job"))
		var v clipJob
		if j != nil {
			v = *j
		}
		mu.Unlock()
		if j == nil {
			http.Error(w, "ไม่พบไฟล์นี้แล้ว ให้ตัดใหม่", 404)
			return
		}
		if r.URL.Query().Get("get") != "1" {
			reply(w, map[string]any{"state": v.State, "pct": v.Pct, "err": v.Err, "note": v.Note, "name": v.Name, "size": v.Size, "sha": v.SHA})
			return
		}
		if v.State != "done" {
			http.Error(w, "ไฟล์ยังไม่เสร็จ", 409)
			return
		}
		usedAt.Store(time.Now().Unix())
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": v.name}))
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeFile(w, r, v.path)
		return
	}
	var q struct {
		ID, Day, Src, Cancel string
		From, To             int
	}
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&q) != nil {
		http.Error(w, "คำขอไม่ถูกต้อง", 400)
		return
	}
	if q.Cancel != "" {
		mu.Lock()
		if j := mine(q.Cancel); j != nil {
			j.cancel()
		}
		mu.Unlock()
		reply(w, true)
		return
	}
	c, rec := camByID(q.ID), Recorder{}
	if !canSee(u, c) {
		http.Error(w, "ไม่มีสิทธิ์ดูย้อนหลัง", 403)
		return
	}
	limit := maxClip
	if q.Src == "nvr" {
		var ok bool
		if c, rec, ok = nvrCam(w, u, q.ID); !ok {
			return
		}
		limit = 1800
	}
	day, err := time.Parse("20060102", q.Day)
	if err != nil || q.From < 0 || q.To > 86399 || q.From >= q.To {
		http.Error(w, "เวลาจบต้องอยู่หลังเวลาเริ่ม", 400)
		return
	}
	if q.To-q.From > limit {
		http.Error(w, fmt.Sprintf("ตัดได้ครั้งละไม่เกิน %d นาที", limit/60), 400)
		return
	}
	id := rnd(12)
	ctx, cancel := context.WithCancel(context.Background())
	name := strings.TrimSpace(badName.ReplaceAllString(c.Name, "-")) + "_" + day.Format("2006-01-02") + "_" + hms(q.From, "-") + "_" + hms(q.To, "-") + ".mp4"
	j := &clipJob{user: u.Name, cam: c.ID, path: filepath.Join(clipDir(), id+".mp4"), name: name, State: "work", born: time.Now(), cancel: cancel}
	mu.Lock()
	busy := 0
	for _, x := range clipJobs {
		if x.State == "work" {
			busy++
		}
	}
	if busy >= 3 {
		mu.Unlock()
		cancel()
		http.Error(w, "กำลังตัดคลิปอื่นอยู่ รอให้เสร็จก่อน", 429)
		return
	}
	clipJobs[id] = j
	mu.Unlock()
	go func() {
		defer cancel()
		ok := false
		guard("clip", func() { runClip(ctx, j, c, rec, day, q.From, q.To); ok = true })
		if !ok {
			j.fail("ตัดคลิปไม่สำเร็จ")
		}
	}()
	reply(w, map[string]string{"job": id})
}
