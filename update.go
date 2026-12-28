package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// อัปเดตอัตโนมัติจาก GitHub Releases
//   1. ถาม releases/latest  2. ดาวน์โหลด zip และตรวจ SHA-256 กับไฟล์ SHA256SUMS
//   3. ลองรันตัวใหม่ด้วย -version  4. สำรอง data.json แล้วสลับไฟล์
//   5. เปิดตัวใหม่และรอจนตอบได้จริง ถ้าไม่ตอบจะคืนรุ่นเดิมให้เอง

// ค่าเหล่านี้ใส่ตอน build (-ldflags -X) ถ้า updateRepo ว่าง = ปิดระบบอัปเดต (รุ่นสำหรับพัฒนา)
var (
	updateRepo = ""
	updateAPI  = "https://api.github.com"
	updateWeb  = "https://github.com"
)

type release struct {
	Version, Notes, URL, Sums, Asset string
}

var (
	upMu     sync.Mutex // กันตรวจ/ติดตั้งซ้อนกัน
	upInfoMu sync.Mutex
	upInfo   struct {
		Latest              *release
		Checked, Err, State string
	}
	upSeen    time.Time // เวลาที่พบรุ่นใหม่ครั้งแรก
	viewers   atomic.Int64
	usedAt    atomic.Int64 // ดูย้อนหลังหรือโหลดคลิปครั้งล่าสุด
	updClient = &http.Client{Timeout: 20 * time.Minute}
	verRx     = regexp.MustCompile(`^v?(\d{1,5})\.(\d{1,5})(?:\.(\d{1,5}))?$`)
	sumRx     = regexp.MustCompile(`(?m)^([0-9a-fA-F]{64})[ *]+(\S+)\s*$`)
)

func parseVer(s string) (v [3]int, ok bool) {
	m := verRx.FindStringSubmatch(s)
	if m == nil {
		return v, false
	}
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

func newer(a, b string) bool {
	x, ok1 := parseVer(a)
	y, ok2 := parseVer(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func assetName() string {
	if runtime.GOOS == "windows" {
		return "camview-setup.zip"
	}
	return "camview-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
}

func exeName(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

func httpGet(u string, max int64) ([]byte, error) {
	r, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "camview")
	res, err := updClient.Do(r)
	if err != nil {
		return nil, fmt.Errorf("ติดต่อ GitHub ไม่ได้ (ตรวจอินเทอร์เน็ต)")
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return nil, fmt.Errorf("ยังไม่มีรุ่นที่เผยแพร่")
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub ตอบ %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return nil, fmt.Errorf("ดาวน์โหลดไม่ครบ")
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("ไฟล์ใหญ่ผิดปกติ")
	}
	return b, nil
}

func fetchLatest() (*release, error) {
	b, err := httpGet(updateAPI+"/repos/"+updateRepo+"/releases/latest", 4<<20)
	if err != nil {
		return nil, err
	}
	var v struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if json.Unmarshal(b, &v) != nil {
		return nil, fmt.Errorf("ข้อมูลรุ่นจาก GitHub ไม่ถูกต้อง")
	}
	if _, ok := parseVer(v.Tag); !ok {
		return nil, fmt.Errorf("เลขเวอร์ชันไม่ถูกต้อง")
	}
	r := &release{Version: strings.TrimPrefix(v.Tag, "v"), Notes: v.Body, Asset: assetName()}
	for _, a := range v.Assets {
		if !strings.HasPrefix(a.URL, updateWeb+"/"+updateRepo+"/releases/download/") {
			continue
		}
		switch a.Name {
		case r.Asset:
			r.URL = a.URL
		case "SHA256SUMS":
			r.Sums = a.URL
		}
	}
	if r.URL == "" || r.Sums == "" {
		return nil, fmt.Errorf("รุ่นนี้ไม่มีไฟล์ติดตั้งครบ")
	}
	return r, nil
}

func setUp(f func()) { upInfoMu.Lock(); f(); upInfoMu.Unlock() }

// checkUpdate ตรวจรุ่นใหม่ คืน nil เมื่อเป็นรุ่นล่าสุดแล้ว
func checkUpdate() (*release, error) {
	r, err := fetchLatest()
	setUp(func() {
		upInfo.Checked, upInfo.Err = time.Now().Format(time.RFC3339), ""
		if err != nil {
			upInfo.Err = err.Error()
			return
		}
		if !newer(r.Version, version) {
			r = nil
		}
		if r != nil && (upInfo.Latest == nil || upInfo.Latest.Version != r.Version) {
			upSeen = time.Now()
		}
		upInfo.Latest = r
	})
	if err != nil {
		return nil, err
	}
	return r, nil
}

// ไฟล์ที่ยอมให้อัปเดตเขียนทับ (ไม่มีไฟล์ข้อมูลของผู้ใช้)
func updateFiles() []string {
	l := []string{exeName("camview"), exeName("go2rtc"), "README.txt", "LICENSE.txt", "THIRD-PARTY-NOTICES.txt"}
	if runtime.GOOS == "windows" {
		l = append(l, "camview.ico", "firewall.bat", "reset-admin.bat")
	}
	return l
}

func updateDir() string { return filepath.Join(dir, "update") }

// download ดึง zip ตรวจ SHA-256 แตกไฟล์ลง update/new และลองรันตัวใหม่
func download(r *release) error {
	sums, err := httpGet(r.Sums, 1<<20)
	if err != nil {
		return err
	}
	want := ""
	for _, m := range sumRx.FindAllStringSubmatch(string(sums), -1) {
		if m[2] == r.Asset {
			want = strings.ToLower(m[1])
		}
	}
	if want == "" {
		return fmt.Errorf("ไม่พบค่าตรวจสอบไฟล์ (SHA256SUMS)")
	}
	b, err := httpGet(r.URL, 200<<20)
	if err != nil {
		return err
	}
	if h := sha256.Sum256(b); hex.EncodeToString(h[:]) != want {
		return fmt.Errorf("ไฟล์อัปเดตไม่ตรงกับค่าตรวจสอบ ยกเลิกการติดตั้ง")
	}
	z, err := zip.NewReader(strings.NewReader(string(b)), int64(len(b)))
	if err != nil {
		return fmt.Errorf("ไฟล์อัปเดตเสียหาย")
	}
	nd := filepath.Join(updateDir(), "new")
	os.RemoveAll(updateDir())
	if err := os.MkdirAll(nd, 0700); err != nil {
		return err
	}
	allow := map[string]bool{}
	for _, f := range updateFiles() {
		allow[f] = true
	}
	for _, e := range z.File {
		n := path.Base(e.Name)
		if e.FileInfo().IsDir() || !allow[n] {
			continue
		}
		if err := unzipTo(e, filepath.Join(nd, n)); err != nil {
			return fmt.Errorf("แตกไฟล์ไม่ได้: %w", err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, filepath.Join(nd, exeName("camview")), "-version").Output()
	if err != nil || strings.TrimSpace(string(out)) != r.Version {
		return fmt.Errorf("รุ่นใหม่เปิดบนเครื่องนี้ไม่ได้ ใช้รุ่นเดิมต่อ")
	}
	return nil
}

func unzipTo(e *zip.File, p string) error {
	in, err := e.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0700)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, 200<<20))
	if e := out.Close(); err == nil {
		err = e
	}
	return err
}

func rename(a, b string) (err error) {
	for i := 0; i < 25; i++ { // Windows ปล่อยไฟล์ช้าหลังโปรแกรมเพิ่งปิด
		if err = os.Rename(a, b); err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

// swapIn สลับไฟล์ใหม่เข้าแทน (Windows เปลี่ยนชื่อ exe ที่กำลังรันได้ แต่เขียนทับไม่ได้) คืนฟังก์ชันย้อนกลับ
func swapIn() (undo func(), err error) {
	nd, od := filepath.Join(updateDir(), "new"), filepath.Join(updateDir(), "old")
	if err := os.MkdirAll(od, 0700); err != nil {
		return func() {}, err
	}
	var done []string
	undo = func() {
		for _, f := range done {
			p := filepath.Join(dir, f)
			if _, err := os.Stat(p); err == nil {
				rename(p, filepath.Join(updateDir(), "bad-"+f))
			}
			if _, err := os.Stat(filepath.Join(od, f)); err == nil {
				if err := rename(filepath.Join(od, f), p); err != nil {
					log.Println("คืนไฟล์เดิมไม่ได้:", err)
				}
			}
		}
	}
	for _, f := range updateFiles() {
		if _, err := os.Stat(filepath.Join(nd, f)); err != nil {
			continue
		}
		p := filepath.Join(dir, f)
		if _, err := os.Stat(p); err == nil {
			if err := rename(p, filepath.Join(od, f)); err != nil {
				return undo, err
			}
		}
		done = append(done, f)
		if err := rename(filepath.Join(nd, f), p); err != nil {
			return undo, err
		}
	}
	return undo, nil
}

func failedMark() string { return filepath.Join(dir, "update-failed.txt") }
func failedVersion() string {
	b, _ := os.ReadFile(failedMark())
	return strings.TrimSpace(string(b))
}

// runsHere: อัปเดตได้เมื่อ exe ที่รันอยู่คือไฟล์ในโฟลเดอร์ข้อมูล (ไม่ใช่ตอนพัฒนา)
func runsHere() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	a, e1 := os.Stat(exe)
	b, e2 := os.Stat(filepath.Join(dir, exeName("camview")))
	return e1 == nil && e2 == nil && os.SameFile(a, b)
}

func updatable() bool { return updateRepo != "" && runsHere() }

func launch() (*exec.Cmd, error) {
	a := []string{"-background", "-wait"}
	if slices.Contains(os.Args, "-boot") {
		a = append(a, "-boot")
	}
	c := exec.Command(filepath.Join(dir, exeName("camview")), a...)
	c.Dir = dir
	return c, c.Start()
}

// install ติดตั้งรุ่นใหม่ ถ้าสำเร็จโปรแกรมนี้จะปิดตัวเองและรุ่นใหม่ทำงานแทน
func install(r *release) (err error) {
	if !upMu.TryLock() {
		return fmt.Errorf("กำลังอัปเดตอยู่")
	}
	defer upMu.Unlock()
	setUp(func() { upInfo.State = "กำลังดาวน์โหลด…" })
	defer func() {
		setUp(func() {
			upInfo.State = ""
			if err != nil {
				upInfo.Err = err.Error()
			}
		})
	}()
	if err := download(r); err != nil {
		return err
	}
	if err := dailyBackup(true); err != nil {
		return fmt.Errorf("สำรองข้อมูลก่อนอัปเดตไม่ได้: %w", err)
	}
	log.Println("กำลังติดตั้งเวอร์ชัน", r.Version)
	setUp(func() { upInfo.State = "กำลังติดตั้ง…" })
	time.Sleep(time.Second) // ให้หน้าเว็บได้รับคำตอบก่อน
	stopAll()
	undo, err := swapIn()
	if err == nil {
		var c *exec.Cmd
		if c, err = launch(); err == nil {
			died := make(chan struct{})
			go func() { c.Wait(); close(died) }()
			if healthy(r.Version, died) {
				log.Println("อัปเดตเป็นเวอร์ชัน", r.Version, "แล้ว")
				os.Exit(0)
			}
			c.Process.Kill()
			<-died
			err = fmt.Errorf("รุ่นใหม่ไม่ตอบสนอง")
		}
	}
	log.Println("อัปเดตไม่สำเร็จ คืนรุ่นเดิม:", err)
	os.WriteFile(failedMark(), []byte(r.Version), 0600)
	undo()
	if _, err := launch(); err != nil {
		log.Println("เปิดรุ่นเดิมไม่ได้:", err)
		tell("อัปเดตไม่สำเร็จ กรุณาเปิด camview ใหม่")
	}
	os.Exit(1)
	return nil
}

func healthy(want string, died chan struct{}) bool {
	cl := &http.Client{Timeout: 3 * time.Second}
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); {
		select {
		case <-died:
			return false
		case <-time.After(500 * time.Millisecond):
		}
		if runningVersion(cl) == want {
			return true
		}
	}
	return false
}

// runningVersion ถามเวอร์ชันของ camview ที่ฟังพอร์ต 8080 อยู่ (ว่าง = ไม่ใช่ camview)
func runningVersion(cl *http.Client) string {
	res, err := cl.Get("http://127.0.0.1:8080/app/state")
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var v struct{ Version string }
	json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&v)
	return v.Version
}

// watching นับคนดูสด และคนที่ดูย้อนหลังภายใน 10 นาทีที่ผ่านมา (วิดีโอย้อนหลังโหลดเป็นท่อน ไม่ได้ต่อสายค้างไว้)
func watching() int64 {
	n := viewers.Load()
	if time.Now().Unix()-usedAt.Load() < 600 {
		n++
	}
	return n
}

// goodTime ติดตั้งเองเมื่อไม่มีใครดูภาพอยู่ หรือช่วงตี 3–5 หรือรอมาเกิน 24 ชม. แล้ว
func goodTime(now time.Time, watching int64, seen time.Time) bool {
	return watching == 0 || (now.Hour() >= 3 && now.Hour() < 5) || now.Sub(seen) > 24*time.Hour
}

func autoUpdate() {
	if !updatable() {
		return
	}
	time.AfterFunc(3*time.Minute, func() { // ลบไฟล์รุ่นเก่าหลังรุ่นใหม่ทำงานแล้ว
		if upMu.TryLock() {
			defer upMu.Unlock()
			os.RemoveAll(updateDir())
		}
	})
	var last time.Time
	every("update", 45*time.Second, 5*time.Minute, func() {
		mu.Lock()
		off := db.Settings.UpdateOff
		mu.Unlock()
		if time.Since(last) > 6*time.Hour {
			last = time.Now()
			if _, err := checkUpdate(); err != nil {
				log.Println("ตรวจอัปเดตไม่ได้:", err)
			}
		}
		upInfoMu.Lock()
		r, seen := upInfo.Latest, upSeen
		upInfoMu.Unlock()
		if off || r == nil || r.Version == failedVersion() || !clipBusy() || !goodTime(time.Now(), watching(), seen) {
			return
		}
		audit(nil, nil, "update", version+" → "+r.Version)
		if err := install(r); err != nil {
			log.Println("อัปเดตไม่ได้:", err)
			setUp(func() { upInfo.Latest = nil }) // ลองใหม่รอบตรวจถัดไป
		}
	})
}

// updateH หน้าอัปเดต: ดูสถานะ ตรวจ ติดตั้ง เปิด/ปิดอัตโนมัติ (เฉพาะผู้ดูแล)
func updateH(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	if u == nil || u.Role != "admin" {
		http.Error(w, "เฉพาะผู้ดูแล", 403)
		return
	}
	if r.Method != "GET" {
		var q setReq
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&q) != nil {
			http.Error(w, "คำขอไม่ถูกต้อง", 400)
			return
		}
		if q.Action != "auto" && !updatable() {
			http.Error(w, "โปรแกรมชุดนี้ไม่ได้ตั้งค่าให้อัปเดตเอง", 400)
			return
		}
		switch q.Action {
		case "auto":
			mu.Lock()
			db.Settings.UpdateOff = !q.On
			save()
			mu.Unlock()
			audit(r, u, "settings", fmt.Sprintf("auto-update=%v", q.On))
		case "check":
			if _, err := checkUpdate(); err != nil {
				http.Error(w, err.Error(), 502)
				return
			}
		case "install":
			rel, err := checkUpdate()
			if err != nil {
				http.Error(w, err.Error(), 502)
				return
			}
			if rel == nil {
				http.Error(w, "เป็นรุ่นล่าสุดแล้ว", 400)
				return
			}
			audit(r, u, "update", version+" → "+rel.Version)
			go guard("install", func() { install(rel) })
		default:
			http.Error(w, "คำขอไม่ถูกต้อง", 400)
			return
		}
	}
	mu.Lock()
	on := !db.Settings.UpdateOff
	mu.Unlock()
	upInfoMu.Lock()
	out := map[string]any{"version": version, "auto": on, "ready": updatable(), "checked": upInfo.Checked, "err": upInfo.Err, "state": upInfo.State, "failed": failedVersion()}
	if l := upInfo.Latest; l != nil {
		out["latest"], out["notes"] = l.Version, l.Notes
	}
	upInfoMu.Unlock()
	reply(w, out)
}
