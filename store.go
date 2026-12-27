package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"
)

type DB struct {
	Users      []User
	Cameras    []Camera
	Feedback   []Feedback
	Recorders  []Recorder
	Baseline   []Fleet
	BaselineAt string
	Settings   Settings
	Outages    []Outage
	Plans      []Plan
}

var saveFailed atomic.Bool

// writeFile เขียนลงไฟล์ชั่วคราวแล้วค่อยสลับชื่อ ไฟดับกลางคันไฟล์เดิมจึงไม่เสีย
func writeFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	for i := 0; err == nil; i++ {
		e := os.Rename(tmp, path)
		if e == nil {
			return nil
		}
		if i == 9 { // Windows: แอนตี้ไวรัสอาจจับไฟล์ไว้ชั่วครู่
			err = e
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	os.Remove(tmp)
	return err
}

// save บันทึก data.json (เรียกขณะถือ mu)
func save() error {
	b, err := json.Marshal(db)
	if err == nil {
		err = writeFile(filepath.Join(dir, "data.json"), b)
	}
	if err != nil {
		log.Println("บันทึก data.json ไม่ได้:", err)
	}
	saveFailed.Store(err != nil)
	return err
}

func readDB(path string) (d DB, err error) {
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &d)
	}
	return
}

// loadDB อ่าน data.json ถ้าเสียหายจะเก็บไฟล์เสียไว้แล้วใช้ไฟล์สำรองล่าสุดที่อ่านได้
func loadDB() error {
	p := filepath.Join(dir, "data.json")
	for _, f := range globs(filepath.Join(dir, ".*.tmp")) {
		os.Remove(f)
	}
	d, err := readDB(p)
	if err == nil {
		db = d
		return nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	if !errors.As(err, &syn) && !errors.As(err, &typ) {
		return fmt.Errorf("อ่าน data.json ไม่ได้: %w", err)
	}
	log.Println("data.json เสียหาย:", err)
	files := globs(filepath.Join(dir, "backups", "*.json"))
	mod := func(f string) int64 {
		if s, err := os.Stat(f); err == nil {
			return s.ModTime().UnixNano()
		}
		return 0
	}
	slices.SortFunc(files, func(a, b string) int {
		if mod(a) > mod(b) {
			return -1
		}
		return 1
	})
	for _, f := range files {
		d, err := readDB(f)
		if err != nil || !slices.ContainsFunc(d.Users, func(u User) bool { return u.Role == "admin" }) {
			continue
		}
		if err := os.Rename(p, p+".corrupt-"+time.Now().Format("20060102-150405")); err != nil {
			return err
		}
		db = d
		log.Println("กู้คืนการตั้งค่าจากไฟล์สำรอง", filepath.Base(f))
		return save()
	}
	return fmt.Errorf("data.json เสียหายและไม่มีไฟล์สำรองที่ใช้ได้: %w", err)
}

func globs(p string) []string { l, _ := filepath.Glob(p); return l }
