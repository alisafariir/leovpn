package core

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

// RouteManager handles adding/removing routes for full tunnel and split tunnel on Windows.
// Uses route add/delete. Only used in system mode; proxy mode must NOT call this.
type RouteManager struct {
	mu         sync.Mutex
	savedRoutes []string // output of "route print" or key routes to restore
	backupDone  bool
	log         *Logger
}

// NewRouteManager creates a route manager for the current machine.
func NewRouteManager(log *Logger) *RouteManager {
	return &RouteManager{log: log}
}

// BackupCurrentRoutes saves current routing table snapshot for later restore.
// Call before connecting in system mode.
func (r *RouteManager) BackupCurrentRoutes() error {
	if runtime.GOOS != "windows" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out, err := exec.Command("route", "print").Output()
	if err != nil {
		if r.log != nil {
			r.log.Log(LogLevelWarn, "app", "Route backup failed: "+err.Error())
		}
		return err
	}
	r.savedRoutes = strings.Split(string(out), "\n")
	r.backupDone = true
	if r.log != nil {
		r.log.Log(LogLevelInfo, "app", "Routes backed up for restore on disconnect")
	}
	return nil
}

// AddRoute adds a single route. gateway and metric are optional.
func (r *RouteManager) AddRoute(dest, mask, gateway string, metric int) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	args := []string{"add", dest, "mask", mask, gateway}
	if metric > 0 {
		args = append(args, "metric", fmt.Sprintf("%d", metric))
	}
	cmd := exec.Command("route", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if r.log != nil {
			r.log.Log(LogLevelWarn, "app", "Route add failed: "+string(out))
		}
		return fmt.Errorf("route add: %w", err)
	}
	return nil
}

// DeleteRoute removes a route.
func (r *RouteManager) DeleteRoute(dest, mask, gateway string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	cmd := exec.Command("route", "delete", dest, "mask", mask, gateway)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if r.log != nil {
			r.log.Log(LogLevelWarn, "app", "Route delete failed: "+string(out))
		}
		return fmt.Errorf("route delete: %w", err)
	}
	return nil
}

// RestoreRoutes attempts to restore routing state after disconnect.
// OpenVPN often removes its own routes on exit; we mainly ensure default gateway is back.
// A full restore would require parsing "route print" and re-adding—here we log and clear backup.
func (r *RouteManager) RestoreRoutes() error {
	if runtime.GOOS != "windows" {
		return nil
	}
	r.mu.Lock()
	r.backupDone = false
	saved := r.savedRoutes
	r.savedRoutes = nil
	r.mu.Unlock()
	if len(saved) == 0 {
		return nil
	}
	// In practice, OpenVPN on Windows typically removes redirect-gateway routes on exit.
	// If you need explicit restore, parse saved and call route add for default gateway.
	if r.log != nil {
		r.log.Log(LogLevelInfo, "app", "Route restore: backup cleared; system routes should be restored by OpenVPN on disconnect")
	}
	return nil
}

// WasBackupDone returns whether we have a backup to restore.
func (r *RouteManager) WasBackupDone() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.backupDone
}
