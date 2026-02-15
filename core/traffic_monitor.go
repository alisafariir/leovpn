package core

import (
	"encoding/json"
	"os/exec"
	"runtime"
	"sync"
	"time"
)

// TrafficStats holds real-time upload/download and total usage.
type TrafficStats struct {
	UploadSpeedBps   uint64  `json:"upload_speed_bps"`
	DownloadSpeedBps uint64  `json:"download_speed_bps"`
	TotalUploadBytes uint64  `json:"total_upload_bytes"`
	TotalDownloadBytes uint64 `json:"total_download_bytes"`
	SessionUploadBytes uint64 `json:"session_upload_bytes"`
	SessionDownloadBytes uint64 `json:"session_download_bytes"`
	SessionDurationSec int64  `json:"session_duration_sec"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// TrafficMonitor polls Windows network interface stats and computes speeds.
type TrafficMonitor struct {
	mu          sync.RWMutex
	stats       TrafficStats
	lastIn      uint64
	lastOut     uint64
	lastTime    time.Time
	sessionStart time.Time
	running     bool
	stopCh      chan struct{}
	log         *Logger
}

// NewTrafficMonitor creates a traffic monitor. Call Start() to begin polling.
func NewTrafficMonitor(log *Logger) *TrafficMonitor {
	return &TrafficMonitor{log: log}
}

// Start begins polling every 1 second. Safe to call multiple times (no-op if already running).
func (t *TrafficMonitor) Start() {
	t.mu.Lock()
	if t.running {
		t.mu.Unlock()
		return
	}
	t.running = true
	t.stopCh = make(chan struct{})
	t.sessionStart = time.Now()
	t.lastTime = time.Now()
	t.mu.Unlock()
	go t.loop()
}

// Stop stops the polling loop.
func (t *TrafficMonitor) Stop() {
	t.mu.Lock()
	if !t.running {
		t.mu.Unlock()
		return
	}
	t.running = false
	close(t.stopCh)
	t.mu.Unlock()
}

// GetStats returns a copy of the current stats.
func (t *TrafficMonitor) GetStats() TrafficStats {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.stats
}

// ResetSession zeros session counters and restarts session start time.
func (t *TrafficMonitor) ResetSession() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sessionStart = time.Now()
	t.stats.SessionUploadBytes = 0
	t.stats.SessionDownloadBytes = 0
	t.lastIn = 0
	t.lastOut = 0
	t.lastTime = time.Now()
}

func (t *TrafficMonitor) loop() {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-t.stopCh:
			return
		case <-ticker.C:
			t.poll()
		}
	}
}

func (t *TrafficMonitor) poll() {
	if runtime.GOOS != "windows" {
		return
	}
	in, out, err := getWindowsInterfaceStats()
	if err != nil {
		if t.log != nil {
			t.log.Log(LogLevelDebug, "app", "Traffic poll failed: "+err.Error())
		}
		return
	}
	t.mu.Lock()
	now := time.Now()
	elapsed := now.Sub(t.lastTime).Seconds()
	if elapsed <= 0 {
		t.mu.Unlock()
		return
	}
	// Speed = delta bytes / delta time
	var upSpeed, downSpeed uint64
	if t.lastTime.IsZero() {
		t.lastIn = in
		t.lastOut = out
		t.lastTime = now
	} else {
		deltaIn := in - t.lastIn
		deltaOut := out - t.lastOut
		downSpeed = uint64(float64(deltaIn) / elapsed)
		upSpeed = uint64(float64(deltaOut) / elapsed)
		t.stats.SessionDownloadBytes += deltaIn
		t.stats.SessionUploadBytes += deltaOut
		t.lastIn = in
		t.lastOut = out
		t.lastTime = now
	}
	// Fix session bytes: we want cumulative since session start. Use in/out as total and subtract initial.
	t.stats.DownloadSpeedBps = downSpeed
	t.stats.UploadSpeedBps = upSpeed
	t.stats.TotalDownloadBytes = in
	t.stats.TotalUploadBytes = out
	t.stats.SessionDurationSec = int64(now.Sub(t.sessionStart).Seconds())
	t.stats.UpdatedAt = now
	t.mu.Unlock()
}

// getWindowsInterfaceStats returns total received and sent bytes across interfaces via PowerShell.
func getWindowsInterfaceStats() (received, sent uint64, err error) {
	// Get-NetAdapterStatistics returns ReceivedBytes and SentBytes per adapter.
	script := `Get-NetAdapterStatistics | Measure-Object -Property ReceivedBytes, SentBytes -Sum | Select-Object @{n='ReceivedBytes';e={$_.Sum}}, @{n='SentBytes';e={($_.Sum)} }`
	// Simpler: sum per adapter
	script = `$r=0;$s=0; Get-NetAdapterStatistics | ForEach-Object { $r += $_.ReceivedBytes; $s += $_.SentBytes }; [PSCustomObject]@{ReceivedBytes=$r;SentBytes=$s} | ConvertTo-Json`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	setHideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return 0, 0, err
	}
	var v struct {
		ReceivedBytes uint64 `json:"ReceivedBytes"`
		SentBytes     uint64 `json:"SentBytes"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return 0, 0, err
	}
	return v.ReceivedBytes, v.SentBytes, nil
}

