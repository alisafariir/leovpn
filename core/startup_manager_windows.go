//go:build windows

package core

import (
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/windows/registry"
)

// StartupManager manages "Start with Windows" via HKCU\...\Run.
type StartupManager struct {
	mu          sync.Mutex
	enabled     bool
	autoConnect bool
	exePath     string
	runKey      string
	log         *Logger
}

const runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
const AppName = "VPNClient"

func NewStartupManager(exePath string, log *Logger) *StartupManager {
	return &StartupManager{exePath: exePath, runKey: runKeyPath, log: log}
}

func (s *StartupManager) Enable() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := registry.OpenKey(registry.CURRENT_USER, s.runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue(AppName, s.exePath); err != nil {
		return err
	}
	s.enabled = true
	if s.log != nil {
		s.log.Log(LogLevelInfo, "app", "Start with Windows enabled")
	}
	return nil
}

func (s *StartupManager) Disable() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := registry.OpenKey(registry.CURRENT_USER, s.runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(AppName); err != nil && err != registry.ErrNotExist {
		return err
	}
	s.enabled = false
	if s.log != nil {
		s.log.Log(LogLevelInfo, "app", "Start with Windows disabled")
	}
	return nil
}

func (s *StartupManager) IsEnabled() (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, s.runKey, registry.READ)
	if err != nil {
		return false, err
	}
	defer k.Close()
	_, _, err = k.GetStringValue(AppName)
	if err == registry.ErrNotExist {
		return false, nil
	}
	return err == nil, err
}

func (s *StartupManager) SetAutoConnect(v bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.autoConnect = v
}

func (s *StartupManager) AutoConnect() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.autoConnect
}

func (s *StartupManager) SetExePath(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exePath = path
}

func (s *StartupManager) ExePath() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exePath
}

func (s *StartupManager) ResolveExePath() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exePath != "" {
		return
	}
	path, err := os.Executable()
	if err == nil {
		s.exePath, _ = filepath.Abs(path)
	}
}
