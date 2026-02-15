//go:build !windows

package core

// IsRunningAsAdmin always returns false on non-Windows.
func IsRunningAsAdmin() bool {
	return false
}

// RequestAdminRelaunch is a no-op on non-Windows.
func RequestAdminRelaunch() error {
	return nil
}
