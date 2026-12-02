//go:build !windows

package service

import (
	"os"
	"syscall"
)

func extractUIDGID(fi os.FileInfo) (uint32, uint32) {
	if fi == nil {
		return 0, 0
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st != nil {
		return st.Uid, st.Gid
	}
	return 0, 0
}

func listWindowsDrives() []FileEntry {
	return []FileEntry{
		{
			Name:     "/",
			Path:     "/",
			IsDir:    true,
			Mode:     "drwxr-xr-x",
			Octal:    "0755",
			Mime:     "inode/directory",
		},
	}
}
