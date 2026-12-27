//go:build !windows

package main

import "syscall"

func diskFree(p string) (int64, int64) {
	var s syscall.Statfs_t
	if syscall.Statfs(p, &s) != nil { return -1, -1 }
	return int64(uint64(s.Bavail) * uint64(s.Bsize)), int64(uint64(s.Blocks) * uint64(s.Bsize))
}
