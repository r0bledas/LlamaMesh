//go:build !windows

package sysinfo

func getWindowsMemoryMb() (totalMb int64, availMb int64, ok bool) {
	return 0, 0, false
}
