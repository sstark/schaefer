package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// run runs a command in dir and fails the test on error.
func run(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
}

// isolateJJ keeps the user's jj and git config out of the test.
func isolateJJ(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj not installed")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	cfg := filepath.Join(t.TempDir(), "jj.toml")
	if err := os.WriteFile(cfg, []byte("[user]\nname = \"t\"\nemail = \"t@example.com\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JJ_CONFIG", cfg)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("HOME", t.TempDir())
}

// newHostClone sets up an origin whose main has hosts/old.nix and
// hosts/newhost.nix, with a bookmark target-old but none for newhost, and
// returns a fresh jj clone of it, as on a new host.
func newHostClone(t *testing.T) string {
	isolateJJ(t)
	base := t.TempDir()
	up := filepath.Join(base, "up")
	run(t, base, "jj", "git", "init", "--colocate", "up")
	if err := os.MkdirAll(filepath.Join(up, "hosts"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"old", "newhost", "common"} {
		if err := os.WriteFile(filepath.Join(up, "hosts", h+".nix"), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(t, up, "jj", "commit", "-m", "init")
	run(t, up, "jj", "bookmark", "create", "main", "target-old", "-r", "@-")
	run(t, base, "git", "clone", "-q", "--bare", filepath.Join(up, ".git"), "origin.git")
	run(t, base, "jj", "git", "clone", "origin.git", "clone")
	return filepath.Join(base, "clone")
}

func TestLoadRepoNewHostWithoutBookmarks(t *testing.T) {
	dir := newHostClone(t)

	st, err := loadRepo(dir)
	if err != nil {
		t.Fatalf("loadRepo: %v", err)
	}
	if st.Main.Local.ID == "" {
		t.Errorf("main not found")
	}
	if _, ok := st.Hosts["common"]; ok {
		t.Errorf("hosts/common.nix taken for a host")
	}

	nh := st.Hosts["newhost"]
	if nh == nil {
		t.Fatalf("newhost from hosts/newhost.nix missing; hosts: %v", hostList(st, ""))
	}
	if nh.HasMark || nh.Target.Origin != "" {
		t.Errorf("newhost: HasMark=%v Origin=%q, want no bookmark at all", nh.HasMark, nh.Target.Origin)
	}

	old := st.Hosts["old"]
	if old == nil {
		t.Fatalf("old missing")
	}
	if old.HasMark {
		t.Errorf("old: target-old is only on origin, but HasMark is set")
	}
	if old.Target.Origin == "" {
		t.Errorf("old: target-old@origin not seen")
	}

	// The info pane must say what to do instead of failing.
	m := &model{repo: st, probes: map[string]Probe{}, width: 200}
	hint := strings.Join(m.hints("newhost", nh, Probe{}, false), "\n")
	if !strings.Contains(hint, "jj bookmark create target-newhost -r main") {
		t.Errorf("newhost hint does not say how to create the bookmark:\n%s", hint)
	}
	hint = strings.Join(m.hints("old", old, Probe{}, false), "\n")
	if !strings.Contains(hint, "jj bookmark track target-old@origin") {
		t.Errorf("old hint does not say how to track the bookmark:\n%s", hint)
	}
}

func TestLoadRepoTrackedBookmark(t *testing.T) {
	dir := newHostClone(t)
	run(t, dir, "jj", "bookmark", "track", "target-old@origin")

	st, err := loadRepo(dir)
	if err != nil {
		t.Fatalf("loadRepo: %v", err)
	}
	old := st.Hosts["old"]
	if old == nil || !old.HasMark || !old.Target.Pushed() || len(old.Missing) != 0 {
		t.Errorf("old after tracking: %+v", old)
	}
}
