//go:build windows

package service

import (
	"os"
	"path/filepath"
)

func isPathDirectWritable(p string) bool {
	if fi, err := os.Stat(p); err == nil {
		if fi.Mode().Perm()&0o200 == 0 {
			return false
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return false
		}
		_ = f.Close()
		return true
	}
	parent := filepath.Dir(p)
	for {
		if fi, err := os.Stat(parent); err == nil {
			return fi.IsDir()
		}
		next := filepath.Dir(parent)
		if next == parent {
			return false
		}
		parent = next
	}
}
