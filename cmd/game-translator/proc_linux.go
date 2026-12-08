//go:build linux

package main

import (
	"os/exec"
	"syscall"
)

func setParentDeathSig(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}
