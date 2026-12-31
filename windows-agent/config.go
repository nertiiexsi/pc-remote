package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

type Shortcut struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Icon    string   `json:"icon"`
	Color   string   `json:"color"`
	Type    string   `json:"type"`
	Value   string   `json:"value"`
	Keys    []string `json:"keys,omitempty"`
	Confirm bool     `json:"confirm,omitempty"`
}

type Config struct {
	Host        string     `json:"host"`
	Port        int        `json:"port"`
	Token       string     `json:"token"`
	DeviceName  string     `json:"device_name"`
	TunnelMode  string     `json:"tunnel_mode"`
	TunnelToken string     `json:"tunnel_token"`
	PublicURL   string     `json:"public_url"`
	StreamMode  string     `json:"stream_mode"`
	Shortcuts   []Shortcut `json:"shortcuts"`
}

type ConfigStore struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

func configFilePath() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		appData = "."
	}
	dir := filepath.Join(appData, "PCRemote")
	_ = os.MkdirAll(dir, 0o700)
	return filepath.Join(dir, "config.json")
}

func generateToken() string {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	if err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func defaultShortcuts() []Shortcut {
	return []Shortcut{
		{ID: "alt-tab", Name: "Alt+Tab", Icon: "square.on.square", Color: "blue", Type: "combo", Keys: []string{"alt", "tab"}},
		{ID: "win-d", Name: "Pulpit", Icon: "macwindow", Color: "indigo", Type: "combo", Keys: []string{"win", "d"}},
		{ID: "snip", Name: "Zrzut ekranu", Icon: "camera.viewfinder", Color: "cyan", Type: "combo", Keys: []string{"win", "shift", "s"}},
		{ID: "taskmgr", Name: "Menedżer zadań", Icon: "gauge", Color: "orange", Type: "combo", Keys: []string{"ctrl", "shift", "esc"}},
		{ID: "copy", Name: "Kopiuj", Icon: "doc.on.doc", Color: "teal", Type: "combo", Keys: []string{"ctrl", "c"}},
		{ID: "paste", Name: "Wklej", Icon: "doc.on.clipboard", Color: "green", Type: "combo", Keys: []string{"ctrl", "v"}},
		{ID: "undo", Name: "Cofnij", Icon: "arrow.uturn.backward", Color: "purple", Type: "combo", Keys: []string{"ctrl", "z"}},
		{ID: "close-win", Name: "Alt+F4", Icon: "xmark.square", Color: "red", Type: "combo", Keys: []string{"alt", "f4"}, Confirm: true},
		{ID: "explorer", Name: "Eksplorator", Icon: "folder.fill", Color: "yellow", Type: "launch", Value: "explorer.exe"},
		{ID: "browser", Name: "YouTube", Icon: "play.rectangle.fill", Color: "red", Type: "url", Value: "https://www.youtube.com"},
		{ID: "notepad", Name: "Notatnik", Icon: "note.text", Color: "gray", Type: "launch", Value: "notepad.exe"},
		{ID: "calc", Name: "Kalkulator", Icon: "plus.forwardslash.minus", Color: "mint", Type: "launch", Value: "calc.exe"},
	}
}

func defaultConfig() Config {
	hostName, err := os.Hostname()
	if err != nil || hostName == "" {
		hostName = "Windows PC"
	}
	return Config{
		Host:       "127.0.0.1",
		Port:       8787,
		Token:      generateToken(),
		DeviceName: hostName,
		TunnelMode: "quick",
		StreamMode: "smooth",
		Shortcuts:  defaultShortcuts(),
	}
}

func NewConfigStore(customPath string) (*ConfigStore, error) {
	path := customPath
	if path == "" {
		path = configFilePath()
	}
	store := &ConfigStore{path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		store.cfg = defaultConfig()
		if saveErr := store.saveLocked(); saveErr != nil {
			return nil, saveErr
		}
		return store, nil
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		store.cfg = defaultConfig()
		if saveErr := store.saveLocked(); saveErr != nil {
			return nil, saveErr
		}
		return store, nil
	}
	changed := false
	if cfg.Port <= 0 || cfg.Port > 65535 {
		cfg.Port = 8787
		changed = true
	}
	if cfg.Host == "" {
		cfg.Host = "127.0.0.1"
		changed = true
	}
	if len(cfg.Token) < 24 {
		cfg.Token = generateToken()
		changed = true
	}
	if cfg.DeviceName == "" {
		hostName, err := os.Hostname()
		if err != nil || hostName == "" {
			hostName = "Windows PC"
		}
		cfg.DeviceName = hostName
		changed = true
	}
	if cfg.TunnelMode == "" {
		cfg.TunnelMode = "quick"
		changed = true
	}
	if cfg.StreamMode == "" {
		cfg.StreamMode = "smooth"
		changed = true
	}
	if cfg.Shortcuts == nil {
		cfg.Shortcuts = defaultShortcuts()
		changed = true
	}
	store.cfg = cfg
	if changed {
		if err := store.saveLocked(); err != nil {
			return nil, err
		}
	}
	return store, nil
}

func (s *ConfigStore) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *ConfigStore) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.cfg
	cp.Shortcuts = make([]Shortcut, len(s.cfg.Shortcuts))
	copy(cp.Shortcuts, s.cfg.Shortcuts)
	return cp
}

func (s *ConfigStore) Path() string {
	return s.path
}

func (s *ConfigStore) SetShortcuts(items []Shortcut) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Shortcuts = items
	return s.saveLocked()
}

func (s *ConfigStore) RegenerateToken() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Token = generateToken()
	if err := s.saveLocked(); err != nil {
		return "", err
	}
	return s.cfg.Token, nil
}

func (s *ConfigStore) SetTunnel(mode, token, publicURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.TunnelMode = mode
	s.cfg.TunnelToken = token
	s.cfg.PublicURL = publicURL
	return s.saveLocked()
}

func (s *ConfigStore) SetDeviceName(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == "" {
		return nil
	}
	s.cfg.DeviceName = name
	return s.saveLocked()
}

func (s *ConfigStore) SetStreamMode(mode string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch mode {
	case "ultra", "smooth", "sharp", "client":
		s.cfg.StreamMode = mode
	default:
		s.cfg.StreamMode = "smooth"
	}
	return s.saveLocked()
}
