package core

import (
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

// DNSManager sets and restores DNS on Windows to prevent DNS leak.
// Uses netsh interface ip set dns. Only used in system mode.
type DNSManager struct {
	mu          sync.Mutex
	adapterName string   // e.g. "Ethernet" or "Wi-Fi"
	savedDNS    []string // previous DNS servers to restore
	log         *Logger
}

// NewDNSManager creates a DNS manager.
func NewDNSManager(log *Logger) *DNSManager {
	return &DNSManager{log: log}
}

// GetDefaultAdapter returns the primary network adapter name (first non-loopback with gateway).
func (d *DNSManager) GetDefaultAdapter() (string, error) {
	if runtime.GOOS != "windows" {
		return "", nil
	}
	out, err := exec.Command("netsh", "interface", "ipv4", "show", "config").Output()
	if err != nil {
		return "", err
	}
	// Parse output for adapter name; use the one that has a gateway/DHCP.
	lines := strings.Split(string(out), "\n")
	var current string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Configuration for interface") {
			// "Configuration for interface \"Ethernet\""
			idx := strings.Index(line, "\"")
			if idx >= 0 {
				end := strings.Index(line[idx+1:], "\"")
				if end >= 0 {
					current = line[idx+1 : idx+1+end]
				}
			}
			continue
		}
		if current != "" && (strings.Contains(line, "Default Gateway") && line != "Default Gateway:") ||
			strings.Contains(line, "DHCP enabled") {
			return current, nil
		}
	}
	// Fallback: first interface that isn't Loopback
	for _, line := range lines {
		if strings.HasPrefix(line, "Configuration for interface") {
			idx := strings.Index(line, "\"")
			if idx >= 0 {
				end := strings.Index(line[idx+1:], "\"")
				if end >= 0 {
					return line[idx+1 : idx+1+end], nil
				}
			}
		}
	}
	return "", nil
}

// SaveCurrentDNS reads current DNS for the given adapter (or default).
func (d *DNSManager) SaveCurrentDNS(adapter string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if adapter == "" {
		var err error
		adapter, err = d.GetDefaultAdapter()
		if err != nil || adapter == "" {
			return err
		}
	}
	d.adapterName = adapter
	out, err := exec.Command("netsh", "interface", "ipv4", "show", "config", "name="+adapter).Output()
	if err != nil {
		return err
	}
	// Parse "Statically Configured DNS Servers: 8.8.8.8" or DHCP
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Statically Configured DNS Servers:") {
			servers := strings.TrimSpace(strings.TrimPrefix(line, "Statically Configured DNS Servers:"))
			if servers != "" {
				d.savedDNS = strings.Fields(servers)
			}
			break
		}
	}
	return nil
}

// SetDNS sets DNS servers for the adapter (e.g. VPN DNS to prevent leak).
func (d *DNSManager) SetDNS(adapter string, dnsServers []string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if adapter == "" {
		adapter = d.adapterName
	}
	if adapter == "" {
		var err error
		adapter, err = d.GetDefaultAdapter()
		if err != nil {
			return err
		}
	}
	if len(dnsServers) == 0 {
		return nil
	}
	// netsh interface ip set dns "Ethernet" static 10.8.0.1
	args := []string{"interface", "ipv4", "set", "dns", "name=" + adapter, "static", dnsServers[0]}
	cmd := exec.Command("netsh", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if d.log != nil {
			d.log.Log(LogLevelWarn, "app", "Set DNS failed: "+string(out))
		}
		return err
	}
	if d.log != nil {
		d.log.Log(LogLevelInfo, "app", "DNS set to "+dnsServers[0]+" for "+adapter)
	}
	return nil
}

// RestoreDNS restores previously saved DNS (call on disconnect).
func (d *DNSManager) RestoreDNS() error {
	if runtime.GOOS != "windows" {
		return nil
	}
	d.mu.Lock()
	adapter := d.adapterName
	saved := append([]string(nil), d.savedDNS...)
	d.savedDNS = nil
	d.mu.Unlock()
	if adapter == "" || len(saved) == 0 {
		// Restore to DHCP
		if adapter != "" {
			cmd := exec.Command("netsh", "interface", "ipv4", "set", "dns", "name="+adapter, "dhcp")
			_ = cmd.Run()
		}
		return nil
	}
	args := []string{"interface", "ipv4", "set", "dns", "name=" + adapter, "static", saved[0]}
	cmd := exec.Command("netsh", args...)
	_ = cmd.Run()
	if d.log != nil {
		d.log.Log(LogLevelInfo, "app", "DNS restored for "+adapter)
	}
	return nil
}
