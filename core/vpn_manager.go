package core

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// VPNConnectionState represents current connection state.
type VPNConnectionState string

const (
	StateDisconnected VPNConnectionState = "disconnected"
	StateConnecting   VPNConnectionState = "connecting"
	StateConnected    VPNConnectionState = "connected"
	StateReconnecting VPNConnectionState = "reconnecting"
	StateError        VPNConnectionState = "error"
)

// VPNManager orchestrates OpenVPN, TAP, routes, DNS, kill switch, and optional tun2socks.
type VPNManager struct {
	mu            sync.RWMutex
	state         VPNConnectionState
	profileID     string
	mode          ConnectionMode
	openvpnCmd    *exec.Cmd
	tun2socksCmd  *exec.Cmd
	binDir        string
	appDataDir    string
	log           *Logger
	profileMgr    *ProfileManager
	routeMgr      *RouteManager
	dnsMgr        *DNSManager
	killSwitch    *KillSwitch
	trafficMonitor *TrafficMonitor
	autoReconnect bool
	stateCallback func(VPNConnectionState)
	publicIP      string
	serverLatency int64 // ms
}

// NewVPNManager creates the main VPN orchestrator.
func NewVPNManager(binDir, appDataDir string, log *Logger, profileMgr *ProfileManager,
	routeMgr *RouteManager, dnsMgr *DNSManager, killSwitch *KillSwitch, trafficMonitor *TrafficMonitor) *VPNManager {
	return &VPNManager{
		binDir:         binDir,
		appDataDir:     appDataDir,
		log:            log,
		profileMgr:     profileMgr,
		routeMgr:       routeMgr,
		dnsMgr:         dnsMgr,
		killSwitch:     killSwitch,
		trafficMonitor: trafficMonitor,
		state:          StateDisconnected,
	}
}

// SetStateCallback sets a function called when connection state changes (e.g. for UI).
func (v *VPNManager) SetStateCallback(cb func(VPNConnectionState)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.stateCallback = cb
}

func (v *VPNManager) setState(s VPNConnectionState) {
	v.mu.Lock()
	v.state = s
	cb := v.stateCallback
	v.mu.Unlock()
	if cb != nil {
		cb(s)
	}
}

// SetAutoReconnect enables/disables auto reconnect on disconnect.
func (v *VPNManager) SetAutoReconnect(enabled bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.autoReconnect = enabled
}

// Connect starts VPN with the given profile and mode.
func (v *VPNManager) Connect(profileID string, mode ConnectionMode) error {
	v.mu.Lock()
	if v.state != StateDisconnected && v.state != StateError {
		v.mu.Unlock()
		return fmt.Errorf("already connected or connecting")
	}
	v.profileID = profileID
	v.mode = mode
	v.mu.Unlock()

	profile := v.profileMgr.Get(profileID)
	if profile == nil {
		return fmt.Errorf("profile not found")
	}

	configPath, err := v.profileMgr.GetConfigPath(profileID)
	if err != nil {
		return err
	}

	v.setState(StateConnecting)
	if v.log != nil {
		v.log.Log(LogLevelInfo, "app", "Connecting to "+profile.Name+" mode="+string(mode))
	}

	// Ensure TAP driver is present (system mode)
	if mode == ModeSystem {
		if err := v.ensureTAPDriver(); err != nil {
			v.log.Log(LogLevelWarn, "app", "TAP driver check: "+err.Error())
		}
		if err := v.routeMgr.BackupCurrentRoutes(); err != nil {
			v.log.Log(LogLevelWarn, "app", "Route backup: "+err.Error())
		}
		_ = v.dnsMgr.SaveCurrentDNS("")
	}

	// Build OpenVPN args
	openvpnArgs := v.buildOpenVPNArgs(configPath, profile, mode)
	openvpnPath := filepath.Join(v.binDir, "openvpn.exe")
	if _, err := os.Stat(openvpnPath); err != nil {
		return fmt.Errorf("openvpn not found at %s: %w", openvpnPath, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, openvpnPath, openvpnArgs...)
	cmd.Dir = v.binDir
	cmd.Stdout = v.log.Writer("openvpn")
	cmd.Stderr = v.log.Writer("openvpn")
	setHideWindow(cmd)

	// Auth: use auth-user-pass file if we have credentials
	if profile.HasAuth && profile.Username != "" {
		authFile, err := v.writeAuthFile(profileID)
		if err != nil {
			v.setState(StateError)
			return err
		}
		defer os.Remove(authFile)
		cmd.Args = append(cmd.Args, "--auth-user-pass", authFile)
	}

	v.mu.Lock()
	v.openvpnCmd = cmd
	v.mu.Unlock()

	if err := cmd.Start(); err != nil {
		v.setState(StateError)
		return err
	}

	// Proxy mode: start tun2socks and create SOCKS5 on 127.0.0.1:1080
	if mode == ModeProxy {
		// OpenVPN in proxy mode should NOT redirect gateway; we add that in buildOpenVPNArgs.
		// Start tun2socks after a short delay so TAP is up
		go func() {
			time.Sleep(3 * time.Second)
			v.startTun2socks()
		}()
	}

	v.trafficMonitor.ResetSession()
	v.trafficMonitor.Start()

	// Wait for connection in background; detect disconnect
	go func() {
		err := cmd.Wait()
		cancel()
		v.mu.Lock()
		v.openvpnCmd = nil
		v.mu.Unlock()

		// Stop tun2socks in proxy mode
		if mode == ModeProxy {
			v.stopTun2socks()
		}

		v.trafficMonitor.Stop()

		// Restore routes and DNS (system mode)
		if mode == ModeSystem {
			_ = v.routeMgr.RestoreRoutes()
			_ = v.dnsMgr.RestoreDNS()
		}

		if err != nil {
			v.log.Log(LogLevelWarn, "app", "OpenVPN exited: "+err.Error())
			v.killSwitch.OnVPNDisconnected()
			v.setState(StateError)
			if v.autoReconnect {
				v.setState(StateReconnecting)
				time.Sleep(2 * time.Second)
				_ = v.Connect(profileID, mode)
			} else {
				v.setState(StateDisconnected)
			}
			return
		}
		v.killSwitch.OnVPNConnected()
		v.setState(StateDisconnected)
	}()

	// Consider "connected" when we see "Initialization Sequence Completed" in logs
	go v.waitForConnected(profileID)

	return nil
}

func (v *VPNManager) waitForConnected(profileID string) {
	// Simple: wait a few seconds and then set connected (real impl would parse OpenVPN log)
	time.Sleep(5 * time.Second)
	v.mu.RLock()
	st := v.state
	v.mu.RUnlock()
	if st == StateConnecting {
		v.setState(StateConnected)
		v.profileMgr.UpdateLastConnected(profileID)
		v.killSwitch.OnVPNConnected()
		// Fetch public IP
		go v.detectPublicIP()
	}
}

func (v *VPNManager) buildOpenVPNArgs(configPath string, profile *Profile, mode ConnectionMode) []string {
	args := []string{
		"--config", configPath,
		"--verb", "3",
	}
	if mode == ModeProxy {
		// Proxy mode: do NOT modify system routes; override redirect-gateway from config
		args = append(args, "--redirect-gateway", "no")
	}
	// System mode: full tunnel by default (redirect-gateway often in .ovpn)
	return args
}

func (v *VPNManager) writeAuthFile(profileID string) (string, error) {
	p := v.profileMgr.Get(profileID)
	if p == nil {
		return "", fmt.Errorf("profile not found")
	}
	dir := filepath.Join(v.appDataDir, "tmp")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "auth-*.txt")
	if err != nil {
		return "", err
	}
	// OpenVPN auth-user-pass file: line1=username, line2=password
	if _, err := f.WriteString(p.Username + "\n" + p.Password + "\n"); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func (v *VPNManager) ensureTAPDriver() error {
	tapInstaller := filepath.Join(v.binDir, "tapinstaller.exe")
	if _, err := os.Stat(tapInstaller); err != nil {
		return nil // no installer, assume TAP already installed
	}
	cmd := exec.Command(tapInstaller)
	cmd.Dir = v.binDir
	setHideWindow(cmd)
	return cmd.Run()
}

func (v *VPNManager) startTun2socks() {
	tun2socksPath := filepath.Join(v.binDir, "tun2socks.exe")
	if _, err := os.Stat(tun2socksPath); err != nil {
		v.log.Log(LogLevelWarn, "app", "tun2socks not found, proxy mode limited")
		return
	}
	// Proxy mode: optional tun2socks; local SOCKS5 on 1080 can be provided by a separate component.
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.tun2socksCmd != nil {
		return
	}
	// Example: tun2socks -device "OpenVPN TAP-Windows6" -proxy socks5://127.0.0.1:1080
	// Some builds use -proxy as the destination; here we create SOCKS5 on 1080 elsewhere or use tun2socks that listens on 1080
	cmd := exec.Command(tun2socksPath, "-proxy", "socks5://127.0.0.1:1080")
	cmd.Dir = v.binDir
	cmd.Stdout = v.log.Writer("tun2socks")
	cmd.Stderr = v.log.Writer("tun2socks")
	setHideWindow(cmd)
	if err := cmd.Start(); err != nil {
		v.log.Log(LogLevelWarn, "app", "tun2socks start: "+err.Error())
		return
	}
	v.tun2socksCmd = cmd
	go func() {
		_ = cmd.Wait()
		v.mu.Lock()
		v.tun2socksCmd = nil
		v.mu.Unlock()
	}()
}

func (v *VPNManager) stopTun2socks() {
	v.mu.Lock()
	cmd := v.tun2socksCmd
	v.tun2socksCmd = nil
	v.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// Disconnect stops OpenVPN and cleans up.
func (v *VPNManager) Disconnect() error {
	v.mu.Lock()
	cmd := v.openvpnCmd
	v.openvpnCmd = nil
	v.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		v.setState(StateDisconnected)
		return nil
	}
	if err := cmd.Process.Kill(); err != nil {
		return err
	}
	v.stopTun2socks()
	v.setState(StateDisconnected)
	return nil
}

// State returns current connection state.
func (v *VPNManager) State() VPNConnectionState {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.state
}

// GetPublicIP returns last detected public IP (empty if not yet fetched).
func (v *VPNManager) GetPublicIP() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.publicIP
}

// GetServerLatency returns last measured latency in ms.
func (v *VPNManager) GetServerLatency() int64 {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.serverLatency
}

func (v *VPNManager) detectPublicIP() {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get("https://api.ipify.org")
	if err != nil {
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	ip := strings.TrimSpace(string(body))
	v.mu.Lock()
	v.publicIP = ip
	v.mu.Unlock()
}

// PingTest pings the profile's remote host and returns latency in ms.
func (v *VPNManager) PingTest(profileID string) (latencyMs int64, err error) {
	p := v.profileMgr.Get(profileID)
	if p == nil {
		return 0, fmt.Errorf("profile not found")
	}
	host := p.RemoteHost
	if host == "" {
		return 0, fmt.Errorf("no remote host in profile")
	}
	start := time.Now()
	// Use a TCP dial or ICMP; simple: HTTP to host or ping.exe
	if _, err := exec.LookPath("ping"); err != nil {
		return 0, err
	}
	cmd := exec.Command("ping", "-n", "1", "-w", "3000", host)
	setHideWindow(cmd)
	if err := cmd.Run(); err != nil {
		return 0, err
	}
	latencyMs = time.Since(start).Milliseconds()
	return latencyMs, nil
}

// PingTestFromGo uses HTTP to measure RTT (fallback if ping not available).
func PingTestFromGo(host string) (latencyMs int64, err error) {
	start := time.Now()
	client := &http.Client{Timeout: 5 * time.Second}
	req, _ := http.NewRequest("HEAD", "https://"+host, nil)
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return time.Since(start).Milliseconds(), nil
}
