//go:build !windows

package tray

// Start is a no-op on non-Windows platforms (macOS uses the native Swift menu bar app).
func Start(studioURL string, onQuit func()) {}
