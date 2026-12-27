package main

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
)

// hideWindow ไม่ให้ go2rtc เปิดหน้าต่างดำ (ผู้ใช้เผลอปิดแล้วภาพหายทุกกล้อง)
func hideWindow(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

type jobLimits struct {
	ProcessTime, JobTime    int64
	Flags                   uint32
	MinSet, MaxSet          uintptr
	ActiveLimit             uint32
	Affinity                uintptr
	Priority, Scheduling    uint32
	IO                      [6]uint64
	ProcMem, JobMem         uintptr
	PeakProcMem, PeakJobMem uintptr
}

// job: Windows จะปิด go2rtc ให้เองเมื่อ camview จบ ไม่ว่าจะปิดปกติ ถูก kill หรือค้าง
var job = sync.OnceValue(func() uintptr {
	h, _, _ := kernel32.NewProc("CreateJobObjectW").Call(0, 0)
	if h == 0 {
		return 0
	}
	l := jobLimits{Flags: 0x2000} // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if r, _, _ := kernel32.NewProc("SetInformationJobObject").Call(h, 9, uintptr(unsafe.Pointer(&l)), unsafe.Sizeof(l)); r == 0 {
		return 0
	}
	return h
})

func tieToUs(c *exec.Cmd) {
	j := job()
	if j == 0 {
		return
	}
	p, err := syscall.OpenProcess(0x0101, false, uint32(c.Process.Pid)) // SET_QUOTA | TERMINATE
	if err != nil {
		return
	}
	kernel32.NewProc("AssignProcessToJobObject").Call(j, uintptr(p))
	syscall.CloseHandle(p)
}

// attachConsole ให้โปรแกรมแบบหน้าต่าง (windowsgui) พิมพ์และรับข้อความใน cmd ได้ ใช้กับ -reset
func attachConsole() {
	if r, _, _ := kernel32.NewProc("AttachConsole").Call(^uintptr(0)); r == 0 {
		return
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		os.Stdin = f
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
}

func alertBox(msg string) {
	t, _ := syscall.UTF16PtrFromString(msg)
	c, _ := syscall.UTF16PtrFromString("camview")
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x10)
}
