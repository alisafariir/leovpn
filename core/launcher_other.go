//go:build !windows

package core

func requestAdminRelaunch() error {
	return nil
}
