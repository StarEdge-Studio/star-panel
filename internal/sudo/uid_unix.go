//go:build !windows

package sudo

import "os"

func IsRunningAsRoot() bool {
	return os.Geteuid() == 0
}
