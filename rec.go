package main

import (
	"context"; "log"; "net"; "net/http"; "net/url"; "os"; "path/filepath"; "runtime/debug"; "slices"; "strings"; "sync"; "sync/atomic"; "time"
)

var down = map[string]bool{}
var recording = map[string]context.CancelFunc{}
var recFails = map[string]int{} // จำนวนครั้งที่ดึงภาพไม่สำเร็จติดกัน ใช้ยืดเวลาลองใหม่ (กล้องบางรุ่นล็อกเมื่อรหัสผิดหลายครั้ง)
var missed = map[string]int{}
var stopping atomic.Bool

// guard กันบั๊กในงานเบื้องหลังหนึ่งงานทำให้ทั้งโปรแกรมปิด
func guard(name string, f func()) {
	defer func() { if e := recover(); e != nil { log.Printf("งาน %s ผิดพลาด: %v\n%s", name, e, debug.Stack()) } }()
	f()
}

// every ทำงานซ้ำโดยไม่ซ้อนกัน (รอบใหม่เริ่มหลังรอบเก่าจบ)
func every(name string, first, gap time.Duration, f func()) {
	go func() { time.Sleep(first); for { guard(name, f); time.Sleep(gap) } }()
}

func cameras() []Camera { mu.Lock(); defer mu.Unlock(); return slices.Clone(db.Cameras) }

// watch เริ่มงานเบื้องหลังทั้งหมด: บันทึก ตรวจกล้อง ลบไฟล์เก่า สำรอง แจ้งเตือน
func watch() {
	every("record", 0, 2*time.Second, scheduleRec)
	every("ping", 0, 20*time.Second, pingAll)
	every("clean", 5*time.Second, time.Minute, clean)
	every("last", 10*time.Second, time.Minute, keepAll)
	every("backup", 6*time.Second, time.Hour, func() { dailyBackup(false) })
	every("notify", 18*time.Second, 20*time.Second, notifyDue)
	every("events", 8*time.Second, 10*time.Second, watchEvents)
	every("moved", 40*time.Second, time.Minute, followMoved)
	every("clips", 0, 10*time.Minute, purgeClips)
	every("purge", time.Minute, 10*time.Minute, purge)
}

// purge ล้างข้อมูลชั่วคราวที่หมดอายุ กันหน่วยความจำโตเรื่อยๆ เมื่อเปิดค้างนานหลายเดือน
func purge() {
	now := time.Now()
	mu.Lock()
	for k, s := range sessions { if now.After(s.exp) { delete(sessions, k) } }
	for k, t := range lockT { if now.After(t) { delete(lockT, k) } }
	if len(fails) > 1000 { clear(fails) }
	mu.Unlock()
	auditMu.Lock()
	for k, t := range auditSeen { if now.Sub(t) > 10*time.Minute { delete(auditSeen, k) } }
	auditMu.Unlock()
	purgeNvr()
}

func scheduleRec() {
	f, _ := diskFree(recRoot())
	full := f > 0 && f < 1<<30 // ดิสก์เหลือน้อยกว่า 1 GB: หยุดเริ่มบันทึกใหม่ กันเครื่องค้าง
	mu.Lock(); defer mu.Unlock()
	want := map[string]bool{}
	live, _ := engineLive.Load().(map[string]string)
	for _, c := range db.Cameras {
		want[c.ID] = c.Rec
		if c.Rec && recording[c.ID] == nil && !full && !stopping.Load() && engineReady.Load() && live[c.ID] != "" { // รอให้ตัวส่งภาพรู้จักกล้องก่อน ไม่งั้นครั้งแรกพลาดแล้วต้องรอลองใหม่
			ctx, stop := context.WithTimeout(context.Background(), time.Hour) // ต่อใหม่ทุกชั่วโมง เผื่อกล้องเปลี่ยนความละเอียด
			recording[c.ID] = stop
			go record(ctx, c.ID)
		}
	}
	for id, stop := range recording { if !want[id] { stop() } }
}

// stopRecords ปิดไฟล์ที่กำลังบันทึกให้เรียบร้อยก่อนปิดโปรแกรม
func stopRecords() {
	stopping.Store(true)
	for i := 0; i < 30; i++ {
		mu.Lock(); n := len(recording); for _, stop := range recording { stop() }; mu.Unlock()
		if n == 0 { return }
		time.Sleep(100 * time.Millisecond)
	}
}

func hostPort(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" { return "" }
	port := u.Port()
	if port == "" { port = map[string]string{"rtsp": "554", "rtsps": "322", "http": "80", "https": "443"}[u.Scheme] }
	return net.JoinHostPort(u.Hostname(), port)
}

// pingAll ตรวจทุกเครื่องพร้อมกัน เครื่องบันทึกที่มีหลายช่องถูกตรวจครั้งเดียว
func pingAll() {
	hosts := map[string][]Camera{}
	for _, c := range cameras() { if a := hostPort(c.URL); a != "" { hosts[a] = append(hosts[a], c) } }
	var wg sync.WaitGroup
	for a, l := range hosts { wg.Go(func() { guard("ping", func() {
		conn, err := net.DialTimeout("tcp", a, 4*time.Second)
		if err == nil { conn.Close() }
		pinged(l, err == nil)
	}) }) }
	wg.Wait()
}

// pinged ถือว่าหลุดเมื่อติดต่อไม่ได้ 2 รอบติดกัน (Wi-Fi สะดุดครั้งเดียวไม่นับ)
func pinged(l []Camera, ok bool) {
	mu.Lock(); defer mu.Unlock()
	for _, c := range l {
		cur := findCam(c.ID)
		if cur.ID == "" || cur.URL != c.URL { continue } // ถูกลบหรือแก้ไขระหว่างตรวจ
		id, name := outageKey(c)
		if ok {
			if down[c.ID] { delete(recFails, c.ID) }
			delete(missed, c.ID); delete(down, c.ID); closeOutage(id)
		} else if missed[c.ID]++; missed[c.ID] >= 2 { down[c.ID] = true; openOutage(id, name) }
	}
}

// forget ล้างสถานะของกล้องที่ถูกลบ (เรียกขณะถือ mu)
func forget(c Camera) {
	delete(down, c.ID); delete(missed, c.ID); delete(recFails, c.ID)
	go forgetMotion(c.ID)
	for i := range db.Outages { if o := &db.Outages[i]; o.Cam == c.ID && o.To == "" { o.To = time.Now().Format(time.RFC3339) } }
}

func record(ctx context.Context, id string) {
	defer func() { mu.Lock(); if stop := recording[id]; stop != nil { stop() }; delete(recording, id); mu.Unlock() }()
	guard("record", func() {
		ok := recordFile(ctx, id)
		if ctx.Err() == context.Canceled { return }
		mu.Lock()
		if ok { delete(recFails, id) } else { recFails[id]++ }
		n := recFails[id]
		mu.Unlock()
		if n == 0 { return }
		select { // 10 วิ, 20, 40 ... ไม่เกิน 5 นาที ถ้ากล้องกลับมาออนไลน์จะเริ่มนับใหม่
		case <-ctx.Done():
		case <-time.After(min(10*time.Second<<min(n-1, 5), 5*time.Minute)):
		}
	})
}

// clipLen: โหมดเคลื่อนไหวใช้คลิปสั้น จะได้ทิ้งเฉพาะช่วงที่นิ่งจริง
func clipLen(c Camera) time.Duration { if c.Motion { return time.Minute }; return 5 * time.Minute }

// recordFile บันทึกต่อเนื่องจากสายเดียว แบ่งไฟล์ตรงภาพเต็มโดยไม่มีช่วงขาด คืน true ถ้าได้วิดีโอ
func recordFile(ctx context.Context, id string) bool {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stall := time.AfterFunc(30*time.Second, cancel) // ภาพหยุดมาแต่สายไม่ปิด
	defer stall.Stop()
	r, _ := http.NewRequestWithContext(ctx, "GET", engineAPI+"/stream.mp4?src="+id, nil)
	res, err := http.DefaultClient.Do(r)
	if err != nil { return false }
	defer res.Body.Close()
	if res.StatusCode != 200 { return false }
	m, err := newMP4(res.Body)
	if err != nil { return false }
	d := filepath.Join(recRoot(), id)
	os.MkdirAll(d, 0700)
	var f *os.File
	var began time.Time
	base, got, lv := map[uint32]uint64{}, false, &meter{}
	done := func() bool {
		if f == nil { return true }
		err := f.Close()
		name := f.Name(); f = nil
		if err != nil { log.Println("เขียนไฟล์บันทึกไม่ได้:", err); return false }
		got = true
		only := camByID(id).Motion
		guard("motion", func() { clipDone(id, name, lv.levels(), only) })
		return true
	}
	defer done()
	for {
		x, err := m.next()
		if err != nil {
			if err == errMP4 { log.Println("อ่านวิดีโอจากตัวส่งภาพไม่ได้") }
			return done() && got
		}
		stall.Reset(30 * time.Second)
		if t := m.tracks[x.track]; t.video && x.key && (f == nil || time.Since(began) >= clipLen(camByID(id))) {
			if !done() { return false }
			if low, _ := diskFree(recRoot()); low > 0 && low < 1<<30 { return got } // ดิสก์ใกล้เต็ม: scheduleRec จะเริ่มใหม่เมื่อมีที่
			began, lv = time.Now(), &meter{}
			if f, err = os.OpenFile(filepath.Join(d, began.Format("20060102-150405")+".mp4"), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600); err != nil { f = nil; log.Println("สร้างไฟล์บันทึกไม่ได้:", err); return false }
			if _, err := f.Write(m.init); err != nil { log.Println("เขียนไฟล์บันทึกไม่ได้:", err); return false }
			at := sec(m.tracks, x)
			for i, t := range m.tracks { base[i] = uint64(at * float64(t.scale)) }
		}
		if f == nil { continue }
		x.shift(base[x.track])
		if m.tracks[x.track].video && !x.key { lv.add(sec(m.tracks, x), x.size) }
		if _, err := f.Write(x.bytes()); err != nil { log.Println("เขียนไฟล์บันทึกไม่ได้:", err); return false }
	}
}

var freeSpace = diskFree // ตัวแปรเพื่อให้ทดสอบได้

// clean ลบไฟล์เก่าเกินจำนวนวันหรือเกินขนาดรวมที่ตั้งไว้ (ไม่แตะไฟล์ที่เพิ่งเขียน เพราะอาจกำลังบันทึกอยู่)
func clean() {
	type file struct { path string; size int64; mod time.Time }
	var files []file
	var total int64
	for _, p := range globs(filepath.Join(recRoot(), "*", "*.mp4")) {
		if !recName.MatchString("rec/" + filepath.Base(filepath.Dir(p)) + "/" + filepath.Base(p)) { continue } // โฟลเดอร์ที่ผู้ใช้เลือกอาจมีวิดีโออื่นอยู่ ห้ามลบ
		if s, err := os.Stat(p); err == nil { files = append(files, file{p, s.Size(), s.ModTime()}); total += s.Size() }
	}
	slices.SortFunc(files, func(a, b file) int { return strings.Compare(filepath.Base(a.path), filepath.Base(b.path)) })
	limit, days := capGBV.Load()<<30, time.Duration(keepDaysV.Load())*24*time.Hour
	free, _ := freeSpace(recRoot())
	for _, f := range files {
		age := time.Since(f.mod)
		tight := free > 0 && free < 3<<29 && age > 24*time.Hour // ดิสก์ใกล้เต็ม: ทับของเก่าสุด ไม่งั้นการบันทึกจะหยุดที่ 1 GB (เก็บ 24 ชั่วโมงล่าสุดไว้เสมอ)
		if age < time.Minute || (total <= limit && age <= days && !tight) { continue }
		if os.Remove(f.path) == nil { total -= f.size; free += f.size }
	}
}
