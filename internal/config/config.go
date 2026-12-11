package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const (
	DefaultListenAddr          = "127.0.0.1:43180"
	DefaultProfile             = "wake"
	DefaultIdleNoClientSeconds = 180
	DefaultIdleInactiveSeconds = 900
)

type Config struct {
	ListenAddr          string `json:"listenAddr"`
	Profile             string `json:"profile"`
	IdleNoClientSeconds int    `json:"idleNoClientSeconds"`
	IdleInactiveSeconds int    `json:"idleInactiveSeconds"`
	AutoCloseDisabled   bool   `json:"autoCloseDisabled"`
	AutoWakeOnVisit     bool   `json:"autoWakeOnVisit"`
}

func Default() Config {
	return Config{
		ListenAddr:          DefaultListenAddr,
		Profile:             DefaultProfile,
		IdleNoClientSeconds: DefaultIdleNoClientSeconds,
		IdleInactiveSeconds: DefaultIdleInactiveSeconds,
		AutoWakeOnVisit:     false,
	}
}

func DshHomeDir() (string, error) {
	if env := os.Getenv("DSH_HOME"); env != "" {
		return env, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".dsh"), nil
}

func DefaultPath() (string, error) {
	dshHome, err := DshHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dshHome, "dsh-wake.json"), nil
}

func BridgeTokenPath() (string, error) {
	dshHome, err := DshHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dshHome, "ext-bridge-token"), nil
}

func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), err
	}
	cfg.Normalize()
	return cfg, nil
}

func (c *Config) Normalize() {
	if c.ListenAddr == "" {
		c.ListenAddr = DefaultListenAddr
	}
	if c.Profile == "" {
		c.Profile = DefaultProfile
	}
	if c.IdleNoClientSeconds < 0 {
		c.IdleNoClientSeconds = DefaultIdleNoClientSeconds
	}
	if c.IdleInactiveSeconds < 0 {
		c.IdleInactiveSeconds = DefaultIdleInactiveSeconds
	}
}

func Save(path string, cfg Config) error {
	cfg.Normalize()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
