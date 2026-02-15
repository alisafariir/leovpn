package main

import (
	"context"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"vpn-client/core"
)

// App holds Wails bindings for the frontend.
type App struct {
	ctx        context.Context
	vm         *core.VPNManager
	profileMgr *core.ProfileManager
	log        *core.Logger
	killSwitch *core.KillSwitch
	startup    *core.StartupManager
	traffic    *core.TrafficMonitor
	config     *core.ConfigManager
	binDir     string
	appDataDir string
}

// NewApp creates the application and initializes core components.
func NewApp() (*App, error) {
	exe, _ := os.Executable()
	baseDir := filepath.Dir(exe)
	// Binaries next to exe in production; fallback to ./bin
	binDir := filepath.Join(baseDir, "bin")
	if _, err := os.Stat(binDir); err != nil {
		binDir = "bin"
	}
	appDataDir := filepath.Join(os.Getenv("APPDATA"), "VPNClient")
	if appDataDir == "" || appDataDir == "/VPNClient" {
		appDataDir = filepath.Join(baseDir, "data")
	}

	log := core.NewLogger(appDataDir, 10000)
	_ = log.StartFileLogging("app.log")

	profileMgr, err := core.NewProfileManager(appDataDir, log)
	if err != nil {
		return nil, err
	}

	routeMgr := core.NewRouteManager(log)
	dnsMgr := core.NewDNSManager(log)
	killSwitch := core.NewKillSwitch(log)
	trafficMonitor := core.NewTrafficMonitor(log)
	startup := core.NewStartupManager("", log)
	startup.ResolveExePath()

	vm := core.NewVPNManager(binDir, appDataDir, log, profileMgr, routeMgr, dnsMgr, killSwitch, trafficMonitor)

	config, err := core.NewConfigManager(appDataDir)
	if err != nil {
		return nil, err
	}

	return &App{
		vm:         vm,
		profileMgr: profileMgr,
		log:        log,
		killSwitch: killSwitch,
		startup:    startup,
		traffic:    trafficMonitor,
		config:     config,
		binDir:     binDir,
		appDataDir: appDataDir,
	}, nil
}

// --- Profile ---

// ProfileList returns all profiles (no credentials).
func (a *App) ProfileList() []core.Profile {
	return a.profileMgr.List()
}

// ProfileImport imports an .ovpn file. username/password optional.
func (a *App) ProfileImport(ovpnPath, name, username, password string) (*core.Profile, error) {
	return a.profileMgr.ImportOVPN(ovpnPath, name, username, password)
}

// ChooseOVPNFile opens a native file dialog and returns the selected path, or empty if cancelled.
func (a *App) ChooseOVPNFile() (string, error) {
	if a.ctx == nil {
		return "", nil
	}
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:            "Select .ovpn file",
		DefaultDirectory: "",
		Filters: []runtime.FileFilter{
			{DisplayName: "OpenVPN config (*.ovpn)", Pattern: "*.ovpn"},
			{DisplayName: "All files", Pattern: "*"},
		},
	})
	return path, err
}

// ProfileSetDefault sets the default profile.
func (a *App) ProfileSetDefault(id string) error {
	return a.profileMgr.SetDefault(id)
}

// ProfileDelete deletes a profile.
func (a *App) ProfileDelete(id string) error {
	return a.profileMgr.Delete(id)
}

// ProfileRename renames a profile.
func (a *App) ProfileRename(id, newName string) error {
	return a.profileMgr.Rename(id, newName)
}

// ProfileDuplicate duplicates a profile.
func (a *App) ProfileDuplicate(id, newName string) (*core.Profile, error) {
	return a.profileMgr.Duplicate(id, newName)
}

// ProfileSaveCredentials updates stored credentials (encrypted). Pass empty string to leave unchanged.
func (a *App) ProfileSaveCredentials(id, username, password string) error {
	p := a.profileMgr.Get(id)
	if p == nil {
		return nil
	}
	var u, pw *string
	if username != "" {
		u = &username
	}
	if password != "" {
		pw = &password
	}
	return a.profileMgr.SaveProfile(id, p.Name, u, pw)
}

// --- VPN ---

// Connect connects to the given profile in the given mode (system or proxy).
func (a *App) Connect(profileID string, mode string) error {
	return a.vm.Connect(profileID, core.ConnectionMode(mode))
}

// Disconnect disconnects the current VPN.
func (a *App) Disconnect() error {
	return a.vm.Disconnect()
}

// VPNState returns current state: disconnected, connecting, connected, reconnecting, error.
func (a *App) VPNState() string {
	return string(a.vm.State())
}

// SetVPNStateCallback is not directly callable from JS; use events or polling.
// We expose GetVPNState and the frontend can poll or we use runtime.Events.
func (a *App) SetAutoReconnect(enabled bool) {
	a.vm.SetAutoReconnect(enabled)
}

// GetPublicIP returns the last detected public IP after connection.
func (a *App) GetPublicIP() string {
	return a.vm.GetPublicIP()
}

// PingTest runs a ping test for the profile and returns latency ms.
func (a *App) PingTest(profileID string) (int64, error) {
	return a.vm.PingTest(profileID)
}

// --- Kill Switch ---

// KillSwitchEnable enables kill switch.
func (a *App) KillSwitchEnable() {
	a.killSwitch.Enable()
}

// KillSwitchDisable disables kill switch and removes rules.
func (a *App) KillSwitchDisable() {
	a.killSwitch.Disable()
}

// KillSwitchIsEnabled returns whether kill switch is on.
func (a *App) KillSwitchIsEnabled() bool {
	return a.killSwitch.IsEnabled()
}

// --- Startup ---

// StartupEnable adds app to Windows Run key.
func (a *App) StartupEnable() error {
	return a.startup.Enable()
}

// StartupDisable removes app from Run key.
func (a *App) StartupDisable() error {
	return a.startup.Disable()
}

// StartupIsEnabled returns whether Start with Windows is on.
func (a *App) StartupIsEnabled() (bool, error) {
	return a.startup.IsEnabled()
}

// StartupSetAutoConnect sets auto-connect to last profile on startup.
func (a *App) StartupSetAutoConnect(enabled bool) {
	a.startup.SetAutoConnect(enabled)
}

// StartupGetAutoConnect returns auto-connect setting.
func (a *App) StartupGetAutoConnect() bool {
	return a.startup.AutoConnect()
}

// --- Traffic ---

// TrafficStats returns current upload/download speed and session stats.
func (a *App) TrafficStats() core.TrafficStats {
	return a.traffic.GetStats()
}

// --- Logs ---

// LogGetEntries returns recent log entries, optionally filtered by level. levelFilter empty = all.
func (a *App) LogGetEntries(levelFilter string, limit int) []core.LogEntry {
	return a.log.GetEntries(core.LogLevel(levelFilter), limit)
}

// LogExport exports logs to the given path.
func (a *App) LogExport(path string) error {
	return a.log.ExportLogs(path)
}

// LogSubscribe adds a callback; in Wails we use runtime.Events to push. For now frontend polls LogGetEntries.
// Optional: add a channel and emit via runtime.Events.Emit in a goroutine.
func (a *App) LogSubscribe() {
	// No-op; UI can poll or we add Events in main when creating app
}

// --- Admin ---

// IsAdmin returns whether the app is running as administrator.
func (a *App) IsAdmin() bool {
	return core.IsRunningAsAdmin()
}

// RequestAdmin restarts the app with elevation (UAC prompt).
func (a *App) RequestAdmin() error {
	return core.RequestAdminRelaunch()
}

// --- Paths ---

// GetBinDir returns the directory containing openvpn/tun2socks.
func (a *App) GetBinDir() string {
	return a.binDir
}

// GetAppDataDir returns the app data directory.
func (a *App) GetAppDataDir() string {
	return a.appDataDir
}

// --- Theme ---

// GetTheme returns saved theme: "system", "light", or "dark".
func (a *App) GetTheme() string {
	return a.config.GetTheme()
}

// SetTheme saves theme and persists to config.
func (a *App) SetTheme(theme string) error {
	return a.config.SetTheme(theme)
}
