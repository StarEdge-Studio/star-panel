//go:build !windows

package service

import (
	"os"
	"syscall"
)

func sendOSSignal(pid int, sigName string) error {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	var sig syscall.Signal
	switch sigName {
	case "KILL":
		sig = syscall.SIGKILL
	case "HUP":
		sig = syscall.SIGHUP
	default:
		sig = syscall.SIGTERM
	}
	return proc.Signal(sig)
}
