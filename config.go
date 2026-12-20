package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// HostConfig holds optional per-host overrides from the config file.
type HostConfig struct {
	// SSH destination; defaults to the host name.
	SSH string `toml:"ssh"`
	// Repository path on that host; defaults to ~/git/hm.
	Repo string `toml:"repo"`
	// Disabled hosts are listed but never contacted.
	Disabled bool `toml:"disabled"`
}

// Config is read from $XDG_CONFIG_HOME/schaefer/config.toml (optional).
type Config struct {
	// Local repository path; defaults to ~/git/hm.
	Repo string `toml:"repo"`
	// Seconds until ssh gives up connecting.
	ConnectTimeout int `toml:"connect_timeout"`
	// Forward the local ssh agent to hosts for jobs and shells, so git on the
	// host can reach origin with the local key.
	ForwardAgent bool `toml:"forward_agent"`
	// Minutes between automatic host probes; 0 disables them.
	ProbeInterval int                   `toml:"probe_interval"`
	Hosts         map[string]HostConfig `toml:"hosts"`
}

func configPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "schaefer", "config.toml")
}

func loadConfig(path string) (Config, error) {
	cfg := Config{
		Repo:           "~/git/hm",
		ConnectTimeout: 5,
		ForwardAgent:   true,
		ProbeInterval:  5,
	}
	if _, err := toml.DecodeFile(path, &cfg); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return cfg, err
	}
	cfg.Repo = expandHome(cfg.Repo)
	if cfg.Hosts == nil {
		cfg.Hosts = map[string]HostConfig{}
	}
	return cfg, nil
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p
}

func (c Config) host(name string) HostConfig {
	h := c.Hosts[name]
	if h.SSH == "" {
		h.SSH = name
	}
	return h
}
