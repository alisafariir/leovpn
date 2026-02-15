//go:build !windows

package core

import "sync"

type StartupManager struct {
	mu          sync.Mutex
	enabled     bool
	autoConnect bool
	exePath     string
	runKey      string
	log         *Logger
}

func NewStartupManager(exePath string, log *Logger) *StartupManager {
	return &StartupManager{exePath: exePath, log: log}
}

func (s *StartupManager) Enable() error   { return nil }
func (s *StartupManager) Disable() error  { return nil }
func (s *StartupManager) IsEnabled() (bool, error) { return false, nil }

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

func (s *StartupManager) ResolveExePath() {}
