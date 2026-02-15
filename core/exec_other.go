//go:build !windows

package core

import "os/exec"

func setHideWindow(cmd *exec.Cmd) {}
