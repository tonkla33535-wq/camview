package main

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

func schtasks(a ...string) error {
	c := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "schtasks.exe"), a...)
	hideWindow(c)
	if out, err := c.CombinedOutput(); err != nil {
		return errors.New(strings.TrimSpace(string(out)) + " " + err.Error())
	}
	return nil
}

func bootOn() bool { return schtasks("/Query", "/TN", bootTask) == nil }

// setBoot การสร้างต้องใช้สิทธิ์ผู้ดูแลของ Windows จึงเปิดตัวเองอีกตัวผ่านหน้าต่างขออนุญาต (UAC) ส่วนการปิดทำได้เลย
func setBoot(on bool) error {
	if !on {
		if !bootOn() {
			return nil
		}
		if err := schtasks("/Delete", "/TN", bootTask, "/F"); err != nil {
			log.Println("ปิดการเปิดพร้อมเครื่องไม่ได้:", err)
			return errors.New("ปิดไม่สำเร็จ ลองลบงานชื่อ camview ใน Task Scheduler ของ Windows")
		}
		return nil
	}
	u, err := user.Current()
	if err != nil || !sidRx.MatchString(u.Uid) {
		return errors.New("อ่านบัญชี Windows ไม่ได้")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	c := exec.Command("powershell", "-NoProfile", "-Command", "$ErrorActionPreference='Stop';$p=Start-Process -Verb RunAs -Wait -PassThru -WindowStyle Hidden -FilePath $env:CAMVIEW_EXE -ArgumentList '-boot-on="+u.Uid+"';exit $p.ExitCode")
	c.Env = append(os.Environ(), "CAMVIEW_EXE="+exe)
	hideWindow(c)
	if err := c.Run(); err != nil || !bootOn() {
		return errors.New("ยังไม่ได้เปิดใช้ ต้องกด Yes ในหน้าต่างขออนุญาตของ Windows ที่หน้าจอคอมเครื่องนี้")
	}
	return nil
}

// bootCommand ทำงานในโปรแกรมที่ได้สิทธิ์ผู้ดูแลแล้ว คืนรหัสจบ
func bootCommand(sid string) int {
	exe, err := os.Executable()
	if err != nil || !sidRx.MatchString(sid) {
		return 1
	}
	f, err := os.CreateTemp("", "camview-*.xml")
	if err != nil {
		return 1
	}
	defer os.Remove(f.Name())
	b := []byte{0xff, 0xfe} // schtasks อ่าน UTF-16 ได้แน่นอนกว่า (ชื่อโฟลเดอร์ภาษาไทย)
	for _, x := range utf16.Encode([]rune(bootXML(sid, exe))) {
		b = append(b, byte(x), byte(x>>8))
	}
	f.Write(b)
	f.Close()
	if err := schtasks("/Create", "/TN", bootTask, "/XML", f.Name(), "/F"); err != nil {
		log.Println("ตั้งให้เปิดพร้อมเครื่องไม่ได้:", err)
		return 1
	}
	return 0
}
