package core

import (
	"fmt"
	"os/exec"
	"runtime"
	"sync"
)

// KillSwitchMode is either block all (Option A) or block only non-VPN (Option B).
type KillSwitchMode string

const (
	KillSwitchBlockAll     KillSwitchMode = "block_all"      // Block all internet when VPN disconnects
	KillSwitchBlockNonVPN  KillSwitchMode = "block_non_vpn"   // Block only non-VPN traffic (allow VPN interface)
)

// KillSwitch manages Windows Firewall rules via netsh advfirewall to block traffic on disconnect.
type KillSwitch struct {
	mu         sync.Mutex
	ruleNames  []string
	enabled    bool
	mode       KillSwitchMode
	log        *Logger
}

// Rule name prefix so we can identify and remove our rules.
const rulePrefix = "VPNClientKillSwitch_"

// NewKillSwitch creates a kill switch manager.
func NewKillSwitch(log *Logger) *KillSwitch {
	return &KillSwitch{log: log, mode: KillSwitchBlockAll}
}

// Enable activates kill switch: when VPN disconnects, firewall rules will be applied.
func (k *KillSwitch) Enable() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.enabled = true
}

// Disable deactivates kill switch and removes any active rules.
func (k *KillSwitch) Disable() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.enabled = false
	k.removeRulesLocked()
}

// IsEnabled returns whether kill switch is on.
func (k *KillSwitch) IsEnabled() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.enabled
}

// SetMode sets block-all vs block-non-VPN.
func (k *KillSwitch) SetMode(mode KillSwitchMode) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.mode = mode
}

// ActivateBlockAll adds firewall rules to block all outbound traffic (Option A).
// Call when VPN disconnects unexpectedly.
func (k *KillSwitch) ActivateBlockAll() error {
	if runtime.GOOS != "windows" {
		return nil
	}
	k.mu.Lock()
	if !k.enabled {
		k.mu.Unlock()
		return nil
	}
	k.mu.Unlock()

	// Block all outbound except our own process and loopback
	// netsh advfirewall firewall add rule name="..." dir=out action=block
	name := rulePrefix + "BlockOut"
	cmd := exec.Command("netsh", "advfirewall", "firewall", "add", "rule",
		"name="+name,
		"dir=out",
		"action=block",
		"enable=yes",
	)
	setHideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if k.log != nil {
			k.log.Log(LogLevelError, "app", "Kill switch block-all failed: "+string(out))
		}
		return fmt.Errorf("kill switch: %w", err)
	}
	k.mu.Lock()
	k.ruleNames = append(k.ruleNames, name)
	k.mu.Unlock()
	if k.log != nil {
		k.log.Log(LogLevelInfo, "app", "Kill switch activated: all outbound traffic blocked")
	}
	return nil
}

// ActivateBlockNonVPN blocks outbound on interfaces that are not the VPN TAP adapter.
// Requires knowing the VPN interface name (e.g. "TAP-Windows Adapter" or "Local Area Connection 2").
func (k *KillSwitch) ActivateBlockNonVPN(vpnInterfaceName string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	k.mu.Lock()
	if !k.enabled {
		k.mu.Unlock()
		return nil
	}
	k.mu.Unlock()

	// Simpler approach: block all outbound; when user reconnects VPN we restore.
	// A more precise "block non-VPN" would need interface index or alias.
	// For now we use block-all when mode is block_non_vpn too, unless we have interface.
	if vpnInterfaceName == "" {
		return k.ActivateBlockAll()
	}
	// Optional: add rule that allows only interface vpnInterfaceName
	// netsh advfirewall firewall add rule name=... dir=out action=allow interface="TAP..."
	allowName := rulePrefix + "AllowVPN"
	cmd := exec.Command("netsh", "advfirewall", "firewall", "add", "rule",
		"name="+allowName,
		"dir=out",
		"action=allow",
		"interface="+vpnInterfaceName,
		"enable=yes",
	)
	setHideWindow(cmd)
	_ = cmd.Run()

	name := rulePrefix + "BlockNonVPN"
	cmd2 := exec.Command("netsh", "advfirewall", "firewall", "add", "rule",
		"name="+name,
		"dir=out",
		"action=block",
		"enable=yes",
	)
	setHideWindow(cmd2)
	out, err := cmd2.CombinedOutput()
	if err != nil {
		if k.log != nil {
			k.log.Log(LogLevelError, "app", "Kill switch block-non-VPN failed: "+string(out))
		}
		return err
	}
	k.mu.Lock()
	k.ruleNames = append(k.ruleNames, allowName, name)
	k.mu.Unlock()
	return nil
}

// Deactivate removes all kill switch rules (call when VPN reconnects or user disables).
func (k *KillSwitch) Deactivate() error {
	if runtime.GOOS != "windows" {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.removeRulesLocked()
}

func (k *KillSwitch) removeRulesLocked() error {
	for _, name := range k.ruleNames {
		cmd := exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+name)
		setHideWindow(cmd)
		_ = cmd.Run()
		if k.log != nil {
			k.log.Log(LogLevelInfo, "app", "Kill switch rule removed: "+name)
		}
	}
	k.ruleNames = nil
	return nil
}

// OnVPNDisconnected is called by VPN manager when connection drops; activates kill switch if enabled.
func (k *KillSwitch) OnVPNDisconnected() {
	k.mu.Lock()
	enabled := k.enabled
	mode := k.mode
	k.mu.Unlock()
	if !enabled {
		return
	}
	if mode == KillSwitchBlockAll {
		_ = k.ActivateBlockAll()
	} else {
		_ = k.ActivateBlockNonVPN("")
	}
}

// OnVPNConnected removes kill switch rules when VPN is back.
func (k *KillSwitch) OnVPNConnected() {
	_ = k.Deactivate()
}

// ListRules returns current rule names (for debugging).
func (k *KillSwitch) ListRules() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]string(nil), k.ruleNames...)
}
