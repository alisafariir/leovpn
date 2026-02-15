package core

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ConnectionMode is either system (full/split tunnel) or proxy (tun2socks).
type ConnectionMode string

const (
	ModeSystem ConnectionMode = "system"
	ModeProxy  ConnectionMode = "proxy"
)

// Profile represents a VPN profile (imported .ovpn + optional credentials).
type Profile struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	ConfigPath   string         `json:"config_path"`   // path to .ovpn file
	ConfigBody   string         `json:"config_body"`   // copied content for portability
	Username     string         `json:"-"`             // never serialized in plain
	Password     string         `json:"-"`             // never serialized in plain
	HasAuth      bool           `json:"has_auth"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	LastConnected time.Time     `json:"last_connected,omitempty"`
	IsDefault    bool           `json:"is_default"`
	// Parsed from .ovpn for display
	RemoteHost   string         `json:"remote_host,omitempty"`
	RemotePort   string         `json:"remote_port,omitempty"`
}

// profileStore is the on-disk representation (credentials encrypted).
type profileStore struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	ConfigPath   string    `json:"config_path"`
	ConfigBody   string    `json:"config_body"`
	EncUsername  string    `json:"enc_username,omitempty"`
	EncPassword  string    `json:"enc_password,omitempty"`
	HasAuth      bool      `json:"has_auth"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	LastConnected time.Time `json:"last_connected,omitempty"`
	IsDefault    bool      `json:"is_default"`
	RemoteHost   string    `json:"remote_host,omitempty"`
	RemotePort   string    `json:"remote_port,omitempty"`
}

// ProfileManager handles import, CRUD, and encrypted credential storage.
type ProfileManager struct {
	mu          sync.RWMutex
	profiles    []*Profile
	indexByID   map[string]*Profile
	appDataDir  string
	storePath   string
	secretKey   []byte
	log         *Logger
}

// NewProfileManager initializes the profile manager and loads profiles from disk.
func NewProfileManager(appDataDir string, log *Logger) (*ProfileManager, error) {
	storePath := filepath.Join(appDataDir, "profiles.json")
	key, err := deriveKey(appDataDir)
	if err != nil {
		return nil, err
	}
	pm := &ProfileManager{
		profiles:   make([]*Profile, 0),
		indexByID:  make(map[string]*Profile),
		appDataDir: appDataDir,
		storePath:  storePath,
		secretKey:  key,
		log:        log,
	}
	if err := pm.load(); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return pm, nil
}

func deriveKey(appDataDir string) ([]byte, error) {
	// Use a fixed path + hostname-ish seed so same machine gets same key.
	// In production you might use DPAPI or a key store.
	h := sha256.New()
	h.Write([]byte(appDataDir))
	// Add machine-identifiable data (optional: use windows registry or env)
	h.Write([]byte("vpn-client-v1"))
	return h.Sum(nil)[:32], nil
}

func (pm *ProfileManager) load() error {
	data, err := os.ReadFile(pm.storePath)
	if err != nil {
		return err
	}
	var stored []profileStore
	if err := json.Unmarshal(data, &stored); err != nil {
		return err
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.profiles = make([]*Profile, 0, len(stored))
	pm.indexByID = make(map[string]*Profile)
	for _, s := range stored {
		p := &Profile{
			ID:            s.ID,
			Name:          s.Name,
			ConfigPath:    s.ConfigPath,
			ConfigBody:    s.ConfigBody,
			HasAuth:       s.HasAuth,
			CreatedAt:     s.CreatedAt,
			UpdatedAt:     s.UpdatedAt,
			LastConnected: s.LastConnected,
			IsDefault:     s.IsDefault,
			RemoteHost:    s.RemoteHost,
			RemotePort:    s.RemotePort,
		}
		if s.EncUsername != "" {
			dec, err := decrypt(pm.secretKey, s.EncUsername)
			if err == nil {
				p.Username = dec
			}
		}
		if s.EncPassword != "" {
			dec, err := decrypt(pm.secretKey, s.EncPassword)
			if err == nil {
				p.Password = dec
			}
		}
		pm.profiles = append(pm.profiles, p)
		pm.indexByID[p.ID] = p
	}
	return nil
}

func (pm *ProfileManager) save() error {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	stored := make([]profileStore, 0, len(pm.profiles))
	for _, p := range pm.profiles {
		s := profileStore{
			ID:            p.ID,
			Name:          p.Name,
			ConfigPath:    p.ConfigPath,
			ConfigBody:    p.ConfigBody,
			HasAuth:       p.HasAuth,
			CreatedAt:     p.CreatedAt,
			UpdatedAt:     p.UpdatedAt,
			LastConnected: p.LastConnected,
			IsDefault:     p.IsDefault,
			RemoteHost:    p.RemoteHost,
			RemotePort:    p.RemotePort,
		}
		if p.Username != "" {
			enc, err := encrypt(pm.secretKey, p.Username)
			if err == nil {
				s.EncUsername = enc
			}
		}
		if p.Password != "" {
			enc, err := encrypt(pm.secretKey, p.Password)
			if err == nil {
				s.EncPassword = enc
			}
		}
		stored = append(stored, s)
	}
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(pm.storePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return os.WriteFile(pm.storePath, data, 0600)
}

func encrypt(key []byte, plain string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

func decrypt(key []byte, b64 string) (string, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return "", errors.New("ciphertext too short")
	}
	nonce, ciphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// List returns all profiles (credentials not included in JSON for UI).
func (pm *ProfileManager) List() []Profile {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	out := make([]Profile, 0, len(pm.profiles))
	for _, p := range pm.profiles {
		clone := *p
		clone.Username = ""
		clone.Password = ""
		out = append(out, clone)
	}
	return out
}

// Get returns a profile by ID with decrypted credentials for internal use.
func (pm *ProfileManager) Get(id string) *Profile {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	if p, ok := pm.indexByID[id]; ok {
		clone := *p
		return &clone
	}
	return nil
}

// GetDefault returns the profile marked as default, or the first one.
func (pm *ProfileManager) GetDefault() *Profile {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	for _, p := range pm.profiles {
		if p.IsDefault {
			clone := *p
			return &clone
		}
	}
	if len(pm.profiles) > 0 {
		clone := *pm.profiles[0]
		return &clone
	}
	return nil
}

// ImportOVPN imports an .ovpn file and optionally stores username/password (encrypted).
func (pm *ProfileManager) ImportOVPN(ovpnPath, name, username, password string) (*Profile, error) {
	body, err := os.ReadFile(ovpnPath)
	if err != nil {
		return nil, err
	}
	host, port := parseRemoteFromOVPN(string(body))
	if name == "" {
		name = filepath.Base(ovpnPath)
	}
	id := generateID()
	now := time.Now()
	p := &Profile{
		ID:          id,
		Name:        name,
		ConfigPath:  ovpnPath,
		ConfigBody:  string(body),
		Username:    username,
		Password:    password,
		HasAuth:     username != "" || password != "",
		CreatedAt:   now,
		UpdatedAt:   now,
		RemoteHost:  host,
		RemotePort:  port,
	}
	pm.mu.Lock()
	pm.profiles = append(pm.profiles, p)
	pm.indexByID[p.ID] = p
	// If first profile, set default
	if len(pm.profiles) == 1 {
		p.IsDefault = true
	}
	pm.mu.Unlock()
	if err := pm.save(); err != nil {
		return nil, err
	}
	if pm.log != nil {
		pm.log.Log(LogLevelInfo, "app", "Imported profile: "+name)
	}
	clone := *p
	clone.Username = ""
	clone.Password = ""
	return &clone, nil
}

// SaveProfile copies .ovpn content to app data and updates name/auth.
func (pm *ProfileManager) SaveProfile(id string, name string, username, password *string) error {
	pm.mu.Lock()
	p, ok := pm.indexByID[id]
	if !ok {
		pm.mu.Unlock()
		return errors.New("profile not found")
	}
	if name != "" {
		p.Name = name
	}
	if username != nil {
		p.Username = *username
		p.HasAuth = p.Username != "" || p.Password != ""
	}
	if password != nil {
		p.Password = *password
		p.HasAuth = p.Username != "" || p.Password != ""
	}
	p.UpdatedAt = time.Now()
	pm.mu.Unlock()
	return pm.save()
}

// SetDefault sets the default profile.
func (pm *ProfileManager) SetDefault(id string) error {
	pm.mu.Lock()
	for _, p := range pm.profiles {
		p.IsDefault = (p.ID == id)
	}
	pm.mu.Unlock()
	return pm.save()
}

// Rename updates profile name.
func (pm *ProfileManager) Rename(id, newName string) error {
	return pm.SaveProfile(id, newName, nil, nil)
}

// Delete removes a profile.
func (pm *ProfileManager) Delete(id string) error {
	pm.mu.Lock()
	for i, p := range pm.profiles {
		if p.ID == id {
			pm.profiles = append(pm.profiles[:i], pm.profiles[i+1:]...)
			delete(pm.indexByID, id)
			pm.mu.Unlock()
			return pm.save()
		}
	}
	pm.mu.Unlock()
	return errors.New("profile not found")
}

// Duplicate creates a copy of a profile with a new name and ID.
func (pm *ProfileManager) Duplicate(id, newName string) (*Profile, error) {
	pm.mu.RLock()
	p, ok := pm.indexByID[id]
	if !ok {
		pm.mu.RUnlock()
		return nil, errors.New("profile not found")
	}
	clone := *p
	pm.mu.RUnlock()
	clone.ID = generateID()
	clone.Name = newName
	if newName == "" {
		clone.Name = p.Name + " (copy)"
	}
	clone.CreatedAt = time.Now()
	clone.UpdatedAt = clone.CreatedAt
	clone.IsDefault = false
	pm.mu.Lock()
	pm.profiles = append(pm.profiles, &clone)
	pm.indexByID[clone.ID] = &clone
	pm.mu.Unlock()
	if err := pm.save(); err != nil {
		return nil, err
	}
	c := clone
	c.Username = ""
	c.Password = ""
	return &c, nil
}

// UpdateLastConnected updates last connected time for a profile.
func (pm *ProfileManager) UpdateLastConnected(id string) {
	pm.mu.Lock()
	if p, ok := pm.indexByID[id]; ok {
		p.LastConnected = time.Now()
	}
	pm.mu.Unlock()
	_ = pm.save()
}

// GetConfigPath returns the path to the .ovpn file for a profile.
// If config was imported, we write ConfigBody to a temp file under app data and return that path.
func (pm *ProfileManager) GetConfigPath(id string) (string, error) {
	p := pm.Get(id)
	if p == nil {
		return "", errors.New("profile not found")
	}
	if p.ConfigBody != "" {
		// Use stored copy in app data so we don't depend on original file
		path := filepath.Join(pm.appDataDir, "configs", p.ID+".ovpn")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, []byte(p.ConfigBody), 0600); err != nil {
			return "", err
		}
		return path, nil
	}
	return p.ConfigPath, nil
}

func generateID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)[:12]
}

func parseRemoteFromOVPN(body string) (host, port string) {
	// Simple parse: remote host port
	lines := splitLines(body)
	for _, line := range lines {
		if len(line) > 6 && line[:6] == "remote " {
			fields := splitFields(line[6:])
			if len(fields) >= 1 {
				host = fields[0]
			}
			if len(fields) >= 2 {
				port = fields[1]
			}
			return
		}
	}
	return "", ""
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
			if i < len(s) && s[i] == '\r' {
				start++
			}
		}
	}
	return out
}

func splitFields(s string) []string {
	var out []string
	for len(s) > 0 {
		for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
			s = s[1:]
		}
		if len(s) == 0 {
			break
		}
		i := 0
		for i < len(s) && s[i] != ' ' && s[i] != '\t' {
			i++
		}
		out = append(out, s[:i])
		s = s[i:]
	}
	return out
}
