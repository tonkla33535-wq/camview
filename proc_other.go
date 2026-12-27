//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func hideWindow(*exec.Cmd) {}
func tieToUs(*exec.Cmd)    {}
func attachConsole()       {}
func alertBox(msg string)  { fmt.Fprintln(os.Stderr, msg) }
