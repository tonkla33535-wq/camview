package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeRTSP ตอบ DESCRIBE ด้วยรหัสที่กำหนด (0 = รับสายแล้วเงียบ/ปิด) และนับจำนวนคำขอ
func fakeRTSP(t *testing.T, code int) (string, *atomic.Int32) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	n := &atomic.Int32{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				br := bufio.NewReader(c)
				for {
					l, err := br.ReadString('\n')
					if err != nil {
						return
					}
					if strings.HasPrefix(l, "DESCRIBE") {
						n.Add(1)
					}
					if l == "\r\n" {
						if code == 0 {
							return
						}
						fmt.Fprintf(c, "RTSP/1.0 %d X\r\nWWW-Authenticate: Basic realm=\"x\"\r\n\r\n", code)
					}
				}
			}()
		}
	}()
	return ln.Addr().String(), n
}

func TestHealth(t *testing.T) {
	fresh(t)
	clear(healthCache)
	oldARP, oldStart := arpTable, startedAt
	defer func() { arpTable, startedAt = oldARP, oldStart }()
	arpTable = func() map[string]string { return map[string]string{"127.0.0.3": "aa:aa:aa:aa:aa:02"} }
	good, _ := fakeRTSP(t, 200)
	lock, tries := fakeRTSP(t, 401)
	path, _ := fakeRTSP(t, 404)
	full, _ := fakeRTSP(t, 453)
	hung, _ := fakeRTSP(t, 0)
	web := httptest.NewServer(nil)
	defer web.Close()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().String()
	ln.Close()
	u := func(a string) string { return "rtsp://admin:x@" + a + "/s" }
	db.Cameras = []Camera{{ID: "good", URL: u(good)}, {ID: "lock", URL: u(lock)}, {ID: "path", URL: u(path)}, {ID: "full", URL: u(full)}, {ID: "hung", URL: u(hung)}, {ID: "off", URL: u(closed)}, {ID: "swap", URL: u("127.0.0.3:1"), MAC: "aa:aa:aa:aa:aa:01"}}
	down["good"] = true
	openOutage("good", "G")
	openOutage("off", "O")
	get := func() map[string]Health {
		m := map[string]Health{}
		for _, h := range healthCollect(true) {
			m[h.ID] = h
		}
		return m
	}
	m := get()
	for id, want := range map[string]string{"good": "ok", "lock": "password", "path": "path", "full": "reply", "hung": "hung", "off": "refused", "swap": "other"} {
		if m[id].State != want {
			t.Errorf("%s: ได้ %q ต้องเป็น %q", id, m[id].State, want)
		}
	}
	if down["good"] || m["good"].Since != "" || m["good"].Drops != 1 {
		t.Error("กล้องที่กลับมาแล้วต้องไม่ค้างว่าหลุด", m["good"])
	}
	if m["off"].Since == "" {
		t.Error("ต้องบอกว่าหลุดตั้งแต่เมื่อไหร่")
	}
	// รหัสผิดต้องไม่ถูกลองซ้ำแม้กดตรวจใหม่ (กล้องล็อก)
	n := tries.Load()
	get()
	get()
	if tries.Load() != n {
		t.Error("ลองรหัสผิดซ้ำ", n, tries.Load())
	}
	// ตอบปกติแต่ไม่ได้ภาพนานแล้ว
	startedAt = time.Now().Add(-3 * time.Hour)
	writeFile(lastPath("path"), nil)
	if m = get(); m["good"].State != "ok" {
		t.Error("ไม่มีภาพล่าสุดไม่ควรถือว่าค้าง")
	}
	// พอร์ตภาพเงียบ แต่พอร์ตควบคุมยังตอบ
	c := Camera{URL: "rtsp://127.0.0.1:1/s", Onvif: strings.TrimPrefix(web.URL, "http://")}
	if s := whyDown(c, errors.New("i/o timeout"), arpTable); s != "busy" {
		t.Error("ต้องรู้ว่าเครื่องยังเปิดอยู่", s)
	}
}

func TestHealthAdminOnly(t *testing.T) {
	fresh(t)
	db.Users = []User{{Name: "a", Role: "admin"}}
	w := httptest.NewRecorder()
	healthH(w, local("GET", "/app/health", ""))
	if b, _ := io.ReadAll(w.Body); w.Code != 403 {
		t.Error("เฉพาะผู้ดูแล", w.Code, string(b))
	}
}
