package main

import (
	"bufio"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// จับการเคลื่อนไหวจากขนาดของภาพที่บีบอัดแล้ว: ภาพนิ่งใช้ข้อมูลน้อย พอมีอะไรขยับขนาดจะพุ่งขึ้น
// (ใช้ร่วมกับสัญญาณจากตัวกล้องเองใน events.go) ไม่ต้องถอดรหัสภาพจึงเบาเครื่องและใช้ได้ทุกยี่ห้อ แต่ไม่แม่นเท่าการดูภาพจริง
// จึงตั้งใจให้พลาดไปทาง "เก็บไว้ก่อน" เสมอ: ไม่แน่ใจ อ่านไฟล์ไม่ได้ หรือยังไม่เคยจับได้ = ไม่ลบ

const (
	motionLearn = 1800           // วินาทีที่ต้องเห็นก่อนถึงจะเริ่มทิ้งคลิปนิ่ง
	motionProof = 72 * time.Hour // ต้องเคยจับการเคลื่อนไหวได้ภายในเวลานี้ ไม่งั้นถือว่าจับกล้องนี้ไม่ได้
)

type motionState struct {
	quiet    []float64 // ขนาดภาพช่วงที่นิ่งของแต่ละคลิป ย้อนหลังประมาณหนึ่งวัน
	seen     int       // วินาทีที่ดูมาแล้ว
	proof    time.Time
	pending  string // คลิปนิ่งที่รอดูคลิปถัดไปก่อนทิ้ง
	previous bool   // คลิปก่อนหน้ามีการเคลื่อนไหว
}

var (
	motionMu   sync.Mutex
	motions    = map[string]*motionState{}
	motionSens atomic.Int64 // -1 ต่ำ, 0 ปกติ, 1 สูง
)

// meter เก็บขนาดภาพเฉลี่ยของแต่ละวินาทีระหว่างบันทึก (ไม่นับภาพเต็ม ซึ่งใหญ่เสมอ)
type meter struct{ sum, n []float64 }

func (m *meter) add(at float64, size int) {
	s := int(at)
	if s < 0 || s > 7200 {
		return
	}
	for len(m.sum) <= s {
		m.sum, m.n = append(m.sum, 0), append(m.n, 0)
	}
	m.sum[s] += float64(size)
	m.n[s]++
}

// levels คืนค่าเฉลี่ยต่อวินาที (-1 = ไม่มีภาพ)
func (m *meter) levels() []float64 {
	out := make([]float64, len(m.sum))
	for i := range out {
		if out[i] = -1; m.n[i] > 0 {
			out[i] = m.sum[i] / m.n[i]
		}
	}
	return out
}

// still คือขนาดภาพตอนนิ่ง เทียบจากคลิปที่นิ่งที่สุดในรอบวัน
// (ถ้าเทียบกับช่วงสั้นๆ ห้องที่มีคนเดินต่อเนื่องจะถูกมองว่าเป็นภาพนิ่งแล้วถูกลบ)
func (s *motionState) still() float64 {
	if len(s.quiet) == 0 {
		return 0
	}
	h := slices.Clone(s.quiet)
	slices.Sort(h)
	return h[min(len(h)/20, 10)]
}

// moving คืนวินาทีแรกที่มีการเคลื่อนไหวและจำนวนวินาที (n = 0 คือนิ่ง)
func (s *motionState) moving(l []float64, sens int64) (first, n int) {
	known := []float64{}
	for _, v := range l {
		if v >= 0 {
			known = append(known, v)
		}
	}
	if len(known) >= 10 { // คลิปสั้นมากไม่ใช้เป็นตัวเทียบ
		slices.Sort(known)
		s.quiet = append(s.quiet, known[len(known)/5])
		if len(s.quiet) > 1440 { // หนึ่งวันเมื่อคลิปละหนึ่งนาที
			s.quiet = slices.Clone(s.quiet[len(s.quiet)-1440:])
		}
		s.seen += len(known)
	}
	base := s.still()
	if base == 0 {
		return 0, 0
	}
	k := map[int64]float64{-1: 3.2, 0: 2.2, 1: 1.6}[sens]
	limit := max(base*k, base+200)
	last := -10
	first = -1
	for i, v := range l {
		if v <= limit {
			continue
		}
		if i-last <= 3 { // ต้องต่อเนื่อง วินาทีเดียวโดดๆ มักเป็นสัญญาณรบกวน
			if n == 0 {
				first, n = last, 1
			}
			n++
		}
		last = i
	}
	return max(first, 0), n
}

// clipDone เรียกเมื่อบันทึกจบหนึ่งไฟล์ จดการเคลื่อนไหว และทิ้งคลิปนิ่งถ้ากล้องตั้งไว้
// คลิปที่ติดกับคลิปที่มีการเคลื่อนไหวจะเก็บไว้ด้วย จะได้เห็นก่อนและหลังเหตุการณ์
func clipDone(id, path string, l []float64, only bool) {
	var evFirst, evN int
	if at, e := time.ParseInLocation("20060102-150405", strings.TrimSuffix(filepath.Base(path), ".mp4"), time.Local); e == nil {
		evFirst, evN = eventMotion(id, at, time.Now())
	}
	motionMu.Lock()
	defer motionMu.Unlock()
	s := motions[id]
	if s == nil {
		s = &motionState{}
		motions[id] = s
	}
	if len(l) == 0 {
		s.pending, s.previous = "", true
		return
	}
	first, n := s.moving(l, motionSens.Load())
	if evN > 0 { // กล้องแจ้งเอง เชื่อถือได้กว่า
		first, n = evFirst, max(evN, n)
	}
	if n > 0 {
		s.proof = time.Now()
		noteMotion(id, filepath.Base(path), first, n)
	}
	if s.pending != "" && n == 0 && only {
		if err := os.Remove(s.pending); err != nil {
			log.Println("ลบคลิปที่ไม่มีการเคลื่อนไหวไม่ได้:", err)
		}
	}
	s.pending = ""
	if only && n == 0 && !s.previous && s.seen >= motionLearn && time.Since(s.proof) < motionProof {
		s.pending = path
	}
	s.previous = n > 0
}

func motionFile(id string) string { return filepath.Join(dir, "motion", id+".txt") }

func noteMotion(id, clip string, first, n int) {
	os.MkdirAll(filepath.Join(dir, "motion"), 0700)
	p := motionFile(id)
	if s, err := os.Stat(p); err == nil && s.Size() > 2<<20 { // เก็บครึ่งหลัง (ใหม่กว่า)
		if b, err := os.ReadFile(p); err == nil {
			b = b[len(b)/2:]
			writeFile(p, b[strings.IndexByte(string(b), '\n')+1:])
		}
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, clip, first, n)
}

// readMotion คืนคลิปที่มีการเคลื่อนไหว: ชื่อ → [วินาทีแรก, จำนวนวินาที]
func readMotion(id string) map[string][2]int {
	out := map[string][2]int{}
	motionMu.Lock()
	defer motionMu.Unlock()
	f, err := os.Open(motionFile(id))
	if err != nil {
		return out
	}
	defer f.Close()
	for in := bufio.NewScanner(f); in.Scan(); {
		var name string
		var a, n int
		if k, _ := fmt.Sscan(in.Text(), &name, &a, &n); k == 3 {
			out[name] = [2]int{a, n}
		}
	}
	return out
}

func forgetMotion(id string) {
	motionMu.Lock()
	defer motionMu.Unlock()
	delete(motions, id)
	os.Remove(motionFile(id))
}

// motionH สถานะการจับของแต่ละกล้อง ให้หน้าตั้งค่าบอกได้ว่าใช้กับกล้องนี้ได้จริงไหม
func motionH(w http.ResponseWriter, r *http.Request) {
	if u := current(r); u == nil || u.Role != "admin" {
		http.Error(w, "เฉพาะผู้ดูแล", 403)
		return
	}
	out := map[string]string{}
	cams := cameras()
	motionMu.Lock()
	for _, c := range cams {
		s := motions[c.ID]
		switch {
		case !c.Rec || !c.Motion:
		case s == nil || s.seen < motionLearn:
			out[c.ID] = "learn"
		case time.Since(s.proof) >= motionProof:
			out[c.ID] = "none"
		default:
			out[c.ID] = "ok"
		}
	}
	motionMu.Unlock()
	reply(w, map[string]any{"cams": out, "sens": motionSens.Load()})
}
