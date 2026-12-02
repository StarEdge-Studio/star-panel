//go:build windows

package sudo

func IsRunningAsRoot() bool {
	return false
}
