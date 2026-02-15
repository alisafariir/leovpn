package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// AppConfig holds UI/preferences (e.g. theme).
type AppConfig struct {
	Theme string `json:"theme"` // "system", "light", "dark"
}

const defaultTheme = "system"
const configFilename = "config.json"

// ConfigManager reads/writes config.json in app data dir.
type ConfigManager struct {
	mu     sync.Mutex
	path   string
	config AppConfig
}

// NewConfigManager loads or creates config at appDataDir/config.json.
func NewConfigManager(appDataDir string) (*ConfigManager, error) {
	path := filepath.Join(appDataDir, configFilename)
	c := &ConfigManager{path: path, config: AppConfig{Theme: defaultTheme}}
	if err := c.load(); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return c, nil
}

func (c *ConfigManager) load() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	data, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &c.config)
}

func (c *ConfigManager) save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c.config, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(c.path, data, 0600)
}

// GetTheme returns the saved theme: "system", "light", or "dark".
func (c *ConfigManager) GetTheme() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.config.Theme == "" {
		return defaultTheme
	}
	return c.config.Theme
}

// SetTheme saves the theme and persists to config file.
func (c *ConfigManager) SetTheme(theme string) error {
	if theme != "system" && theme != "light" && theme != "dark" {
		theme = defaultTheme
	}
	c.mu.Lock()
	c.config.Theme = theme
	c.mu.Unlock()
	return c.save()
}
