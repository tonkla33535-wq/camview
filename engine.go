package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// ตัวส่งภาพ (go2rtc) ถูกคุมโดย engineLoop ตัวเดียว: เปิดใหม่เองเมื่อหลุด/ค้าง
// และเพิ่ม/ลบกล้องผ่าน API โดยไม่ต้องรีสตาร์ท ภาพและการบันทึกของกล้องอื่นจึงไม่สะดุด

const engineAPI = "http://127.0.0.1:1984/api"

var (
	engineWant  atomic.Value // map[string]string: สตรีมที่ต้องมี
	engineKick  = make(chan struct{}, 1)
	engineQuit  = make(chan struct{})
	engineDone  = make(chan struct{})
	engineOnce  sync.Once
	engineReady atomic.Bool
	engineLive  atomic.Value // map[string]string: สตรีมที่ go2rtc รับไปแล้ว
	engineHTTP  = &http.Client{Timeout: 5 * time.Second}
)

// startEngine แจ้งรายการกล้องล่าสุดให้ตัวส่งภาพ (เรียกขณะถือ mu ได้ ไม่มี I/O)
func startEngine() {
	s := map[string]string{}
	for _, c := range db.Cameras {
		s[c.ID] = c.URL
		if c.HD != "" {
			s[c.ID+"_hd"] = c.HD
		}
	}
	for id, p := range playbacks {
		s[id] = p.url
	}
	engineWant.Store(s)
	select {
	case engineKick <- struct{}{}:
	default:
	}
}

func engineStreams() map[string]string {
	m, _ := engineWant.Load().(map[string]string)
	return m
}

func engineConfig() string { return filepath.Join(dir, "go2rtc.yaml") }

func writeEngineConfig(s map[string]string) error {
	b, err := json.Marshal(map[string]any{"api": map[string]string{"listen": "127.0.0.1:1984"},
		"rtsp": map[string]string{"listen": "127.0.0.1:8554"}, "webrtc": map[string]string{"listen": ":8555"}, "streams": s})
	if err != nil {
		return err
	}
	return writeFile(engineConfig(), b)
}

func engineCall(method, path string) error {
	r, err := http.NewRequest(method, engineAPI+path, nil)
	if err != nil {
		return err
	}
	res, err := engineHTTP.Do(r)
	if err != nil {
		return fmt.Errorf("go2rtc ไม่ตอบ") // ไม่ส่ง err เดิมต่อ เพราะมี URL ที่มีรหัสกล้อง
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	if res.StatusCode != 200 {
		return fmt.Errorf("go2rtc ตอบ %d", res.StatusCode)
	}
	return nil
}

// syncStreams ปรับสตรีมใน go2rtc ที่กำลังทำงานจาก have ให้เป็น want
func syncStreams(have, want map[string]string) error {
	for id, src := range have {
		if want[id] != "" && id[0] == 'p' {
			continue // ดูย้อนหลังอยู่: เปลี่ยนต้นทางโดยไม่ลบสตรีม (ดู sealPlayback)
		}
		if want[id] != src {
			// go2rtc ลบบรรทัดในไฟล์ตั้งค่าเอง และตอบ 400 ถ้าหาไม่เจอ การลบหลายสตรีมจึงต้องเขียนไฟล์ให้ครบก่อนทุกครั้ง
			if err := writeEngineConfig(have); err != nil {
				return err
			}
			if err := engineCall("DELETE", "/streams?src="+url.QueryEscape(id)); err != nil {
				return err
			}
		}
	}
	for id, src := range want {
		if have[id] != src {
			if err := engineCall("PATCH", "/streams?name="+url.QueryEscape(id)+"&src="+url.QueryEscape(src)); err != nil {
				return err
			}
		}
	}
	return writeEngineConfig(want)
}

// stopOrphan ปิด go2rtc ของ camview ที่ค้างจากครั้งก่อน (ตรวจว่าใช้ไฟล์ตั้งค่าของเราเท่านั้น)
func stopOrphan() {
	res, err := engineHTTP.Get(engineAPI)
	if err != nil {
		return
	}
	var v struct {
		Path string `json:"config_path"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&v)
	res.Body.Close()
	a, e1 := os.Stat(v.Path)
	b, e2 := os.Stat(engineConfig())
	if e1 != nil || e2 != nil || !os.SameFile(a, b) {
		log.Println("พอร์ต 1984 ถูกโปรแกรมอื่นใช้อยู่ ภาพจากกล้องอาจไม่ขึ้น")
		return
	}
	engineCall("POST", "/exit?code=0")
	time.Sleep(500 * time.Millisecond)
}

func engineLoop() {
	defer close(engineDone)
	stopOrphan()
	name := "go2rtc"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	wait := time.Second
	for {
		have := maps.Clone(engineStreams())
		if err := writeEngineConfig(have); err != nil {
			log.Println("เขียน go2rtc.yaml ไม่ได้:", err)
		}
		cmd := exec.Command(filepath.Join(dir, name), "-config", engineConfig())
		hideWindow(cmd)
		began := time.Now()
		if err := cmd.Start(); err != nil {
			log.Println("เปิด go2rtc ไม่ได้:", err)
		} else {
			tieToUs(cmd)
			exited := make(chan struct{})
			go func() { cmd.Wait(); close(exited) }()
			quit := runEngine(have, exited)
			engineReady.Store(false)
			cmd.Process.Kill()
			<-exited
			if quit {
				return
			}
			log.Println("go2rtc หยุดทำงาน กำลังเปิดใหม่")
		}
		if time.Since(began) > time.Minute {
			wait = time.Second
		}
		select {
		case <-engineQuit:
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 30*time.Second)
	}
}

// runEngine เฝ้า go2rtc หนึ่งรอบ คืน true เมื่อสั่งปิดโปรแกรม
func runEngine(have map[string]string, exited chan struct{}) bool {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	bad, began := 0, time.Now()
	for {
		select {
		case <-engineQuit:
			return true
		case <-exited:
			return false
		case <-engineKick:
			if !engineReady.Load() {
				continue // เมื่อพร้อมแล้วจะปรับให้ตรงเอง
			}
			time.Sleep(200 * time.Millisecond) // รวมการเปลี่ยนที่มาติดๆ กัน
		case <-tick.C:
			err := engineCall("GET", "")
			if !engineReady.Load() {
				if err != nil {
					if time.Since(began) > 20*time.Second {
						return false
					}
					continue
				}
				engineLive.Store(maps.Clone(have))
				engineReady.Store(true)
				tick.Reset(10 * time.Second)
			}
			if err == nil {
				bad = 0
			} else if bad++; bad >= 3 {
				log.Println("go2rtc ค้าง")
				return false
			} else {
				continue
			}
		}
		if want := engineStreams(); !maps.Equal(have, want) {
			if err := syncStreams(have, want); err != nil {
				log.Println("ปรับรายการกล้องไม่ได้:", err)
				return false
			}
			have = maps.Clone(want)
			engineLive.Store(maps.Clone(have))
		}
	}
}

func stopEngine() {
	engineOnce.Do(func() { close(engineQuit) })
	select {
	case <-engineDone:
	case <-time.After(5 * time.Second):
	}
}

// waitEngine รอให้ตัวส่งภาพพร้อมและรับกล้อง id แล้ว (id ว่าง = รอแค่ตัวส่งภาพ)
// ไม่งั้นการเปิดภาพทันทีหลังเพิ่มกล้องจะพลาด แล้วหน้าเว็บต้องรอต่อใหม่นาน
func waitEngine(r *http.Request, id string) {
	for i := 0; i < 100; i++ {
		live, _ := engineLive.Load().(map[string]string)
		if engineReady.Load() && live[id] == engineStreams()[id] {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}
