//go:build windows

package core

import "os"

// IsRunningAsAdmin returns true if the current process has elevated privileges.
// Uses a simple heuristic: opening a device that requires admin rights.
func IsRunningAsAdmin() bool {
	f, err := os.Open("\\\\.\\PHYSICALDRIVE0")
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// RequestAdminRelaunch runs the current executable with "runas" (UAC prompt).
// Implemented in launcher_windows.go via ShellExecute.
func RequestAdminRelaunch() error {
	return requestAdminRelaunch()
}
