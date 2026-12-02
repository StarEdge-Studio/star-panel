//go:build windows

package service

import (
	"os"

	"github.com/shirou/gopsutil/v4/disk"
)

func extractUIDGID(fi os.FileInfo) (uint32, uint32) {
	return 0, 0
}

func listWindowsDrives() []FileEntry {
	out := make([]FileEntry, 0)
	for ch := 'A'; ch <= 'Z'; ch++ {
		root := string(ch) + `:\`
		if _, err := os.Stat(root); err == nil {
			var size int64
			if u, err := disk.Usage(root); err == nil && u != nil {
				size = int64(u.Total)
			}
			out = append(out, FileEntry{
				Name:      root,
				Path:      root,
				IsDir:     true,
				IsSymlink: false,
				Size:      size,
				Modified:  0,
				Mode:      "drive",
				Octal:     "0755",
				Mime:      "inode/directory",
			})
		}
	}
	return out
}
