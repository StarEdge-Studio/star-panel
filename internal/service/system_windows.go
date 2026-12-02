//go:build windows

package service

import "os"

func sendOSSignal(pid int, sigName string) error {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return proc.Kill()
}
