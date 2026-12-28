//go:build !windows

package main

import "errors"

func bootOn() bool           { return false }
func setBoot(bool) error     { return errors.New("ใช้ได้เฉพาะบน Windows") }
func bootCommand(string) int { return 1 }
