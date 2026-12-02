//go:build !windows

package service

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func isPathDirectWritable(p string) bool {
	if _, err := os.Stat(p); err == nil {
		return unix.Access(p, unix.W_OK) == nil
	}
	parent := filepath.Dir(p)
	for {
		if _, err := os.Stat(parent); err == nil {
			return unix.Access(parent, unix.W_OK) == nil
		}
		next := filepath.Dir(parent)
		if next == parent {
			return false
		}
		parent = next
	}
}
