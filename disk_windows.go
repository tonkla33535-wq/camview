package main

import ("syscall"; "unsafe")

func diskFree(p string) (int64, int64) {
	pp, _ := syscall.UTF16PtrFromString(p)
	var f, t, tf uint64
	r, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW").Call(uintptr(unsafe.Pointer(pp)), uintptr(unsafe.Pointer(&f)), uintptr(unsafe.Pointer(&t)), uintptr(unsafe.Pointer(&tf)))
	if r == 0 { return -1, -1 }
	return int64(f), int64(t)
}
