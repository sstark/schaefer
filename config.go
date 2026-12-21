package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

// HostConfig holds optional per-host overrides from the config file.
type HostConfig struct {
	// SSH destination; defaults to the host name.
	SSH string `toml:"ssh"`
	// Repository path on that host; defaults to the top-level repo.
	Repo string `toml:"repo"`
	// Disabled hosts are listed but never contacted.
	Disabled bool `toml:"disabled"`
}

// Config is read from $XDG_CONFIG_HOME/schaefer/config.toml (optional).
type Config struct {
	// Repository path on this machine, and the default for other hosts
	// (relative to their home if it is under the local one); ~/git/hm.
	Repo string `toml:"repo"`
	// Seconds until ssh gives up connecting.
	ConnectTimeout int `toml:"connect_timeout"`
	// Forward the local ssh agent to hosts for jobs and shells, so git on the
	// host can reach origin with the local key.
	ForwardAgent bool `toml:"forward_agent"`
	// Minutes between automatic host probes; 0 disables them.
	ProbeInterval int `toml:"probe_interval"`
	// Prefix of the per-host bookmarks: <prefix><host> marks what the host
	// was last switched to.
	TargetPrefix string                `toml:"target_prefix"`
	Hosts        map[string]HostConfig `toml:"hosts"`
}

// A prefix is used unquoted in revsets and shell scripts, so it is kept to
// characters that are safe in both.
var prefixRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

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
		TargetPrefix:   "target-",
	}
	if _, err := toml.DecodeFile(path, &cfg); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return cfg, err
	}
	if !prefixRe.MatchString(cfg.TargetPrefix) {
		return cfg, fmt.Errorf("%s: target_prefix %q: use letters, digits and . _ / - (not first)", path, cfg.TargetPrefix)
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
