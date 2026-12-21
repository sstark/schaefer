package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestParseCommits(t *testing.T) {
	out := "abcdef123456\tkxyzabcd\t1700000000\tfirst line\n" +
		"too\tfew\n" +
		"\n" +
		"0123456789ab\tmnopqrst\t1700000100\tdesc\twith a tab\n"
	got := parseCommits(out)
	want := []Commit{
		{ID: "abcdef123456", Change: "kxyzabcd", Time: time.Unix(1700000000, 0), Desc: "first line"},
		{ID: "0123456789ab", Change: "mnopqrst", Time: time.Unix(1700000100, 0), Desc: "desc\twith a tab"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseCommits:\n got %+v\nwant %+v", got, want)
	}
	if cs := parseCommits(""); len(cs) != 0 {
		t.Errorf("parseCommits(\"\") = %+v", cs)
	}
}

func TestHostFiles(t *testing.T) {
	dir := t.TempDir()
	if hs := hostFiles(dir, "hosts/*.nix"); len(hs) != 0 {
		t.Errorf("no hosts dir: got %v", hs)
	}
	for _, f := range []string{
		"hosts/a.nix", "hosts/b.nix", "hosts/common.nix", "hosts/notes.md", "hosts/sub/c.nix",
		"hosts/bad name.nix", "hosts/-x.nix",
		"machines/m1/home.nix", "machines/m2/home.nix", "machines/m3/other.nix",
		"hm-x.nix", "hm-y.nix", "hm-.nix",
	} {
		p := filepath.Join(dir, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o644)
	}
	for _, c := range []struct {
		pattern string
		want    []string
	}{
		// common is a name like any other here; ignore_hosts drops it later
		{"hosts/*.nix", []string{"a", "b", "common"}},
		{"machines/*/home.nix", []string{"m1", "m2"}},
		{"hm-*.nix", []string{"x", "y"}}, // hm-.nix names no host
		{"", nil},
		{"nothing/*.nix", nil},
	} {
		got := hostFiles(dir, c.pattern)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("hostFiles(%q) = %v, want %v", c.pattern, got, c.want)
		}
	}
}

func TestCheckHostFiles(t *testing.T) {
	for _, ok := range []string{"", "hosts/*.nix", "machines/*/home.nix", "*.nix"} {
		if err := checkHostFiles(ok); err != nil {
			t.Errorf("checkHostFiles(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"hosts/a.nix", "*/*.nix", "hosts/?.nix", "hosts/[ab].nix", "/etc/*.nix", "../*.nix", "a/../../*.nix"} {
		if err := checkHostFiles(bad); err == nil {
			t.Errorf("checkHostFiles(%q): no error", bad)
		}
	}
}

func TestHostList(t *testing.T) {
	st := &RepoState{Hosts: map[string]*HostRef{"zeta": {}, "Beta": {}, "alpha": {}, "me": {}}}
	if got, want := hostList(st, "me"), []string{"me", "alpha", "Beta", "zeta"}; !reflect.DeepEqual(got, want) {
		t.Errorf("hostList = %v, want %v", got, want)
	}
	// the local host need not be in the repository
	if got, want := hostList(st, "other"), []string{"alpha", "Beta", "me", "zeta"}; !reflect.DeepEqual(got, want) {
		t.Errorf("hostList = %v, want %v", got, want)
	}
}

func TestCleanLine(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"plain", "plain"},
		{"crlf\r", "crlf"},
		{"10%\r50%\r100% done", "100% done"},
		{"a\tb", "a    b"},
		{"\x1b[31mred\x1b[0m", "\x1b[31mred\x1b[0m"}, // colours stay
		{"\x1b[2K\x1b[1Gline", "line"},               // erase, cursor movement
		{"\x1b]0;title\x07text", "text"},             // OSC title
		{"\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\", "link"},
		{"\x1b(Bcharset", "charset"},
	} {
		if got := cleanLine(c.in); got != c.want {
			t.Errorf("cleanLine(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLoadConfig(t *testing.T) {
	home, _ := os.UserHomeDir()
	dir := t.TempDir()

	cfg, err := loadConfig(filepath.Join(dir, "missing.toml"))
	if err != nil {
		t.Fatalf("missing config: %v", err)
	}
	if cfg.Repo != filepath.Join(home, "git/hm") || cfg.ConnectTimeout != 5 || !cfg.ForwardAgent ||
		cfg.ProbeInterval != 5 || cfg.TargetPrefix != "target-" || cfg.HostFiles != "hosts/*.nix" ||
		!reflect.DeepEqual(cfg.IgnoreHosts, []string{"common", "default"}) || cfg.Hosts == nil {
		t.Errorf("defaults: %+v", cfg)
	}

	p := filepath.Join(dir, "config.toml")
	os.WriteFile(p, []byte(`
repo = "~/src/hm"
connect_timeout = 2
forward_agent = false
target_prefix = "deployed/"
host_files = "machines/*/home.nix"
ignore_hosts = ["base"]
[hosts.work]
ssh = "me@work.example"
repo = "/srv/hm"
disabled = true
`), 0o644)
	cfg, err = loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Repo != filepath.Join(home, "src/hm") || cfg.ConnectTimeout != 2 || cfg.ForwardAgent || cfg.ProbeInterval != 5 ||
		cfg.TargetPrefix != "deployed/" || cfg.HostFiles != "machines/*/home.nix" ||
		!reflect.DeepEqual(cfg.IgnoreHosts, []string{"base"}) {
		t.Errorf("overrides: %+v", cfg)
	}
	if h := cfg.host("work"); h != (HostConfig{SSH: "me@work.example", Repo: "/srv/hm", Disabled: true}) {
		t.Errorf("host work: %+v", h)
	}
	if h := cfg.host("other"); h != (HostConfig{SSH: "other"}) {
		t.Errorf("host other: %+v", h)
	}

	os.WriteFile(p, []byte("repo = \n"), 0o644)
	if _, err := loadConfig(p); err == nil {
		t.Errorf("broken config: no error")
	}

	// the prefix goes unquoted into revsets and scripts
	for _, bad := range []string{"", "-x", "a b", "t'", `t"`, "t$x", "a|b", "x@"} {
		os.WriteFile(p, []byte(fmt.Sprintf("target_prefix = %q\n", bad)), 0o644)
		if _, err := loadConfig(p); err == nil || !strings.Contains(err.Error(), "target_prefix") {
			t.Errorf("target_prefix %q: err = %v", bad, err)
		}
	}
	// an empty list replaces the default, and so does an empty host_files
	os.WriteFile(p, []byte("ignore_hosts = []\nhost_files = \"\"\n"), 0o644)
	if cfg, err := loadConfig(p); err != nil || len(cfg.IgnoreHosts) != 0 || cfg.HostFiles != "" {
		t.Errorf("empty ignore_hosts and host_files: %v, %q, %q", err, cfg.IgnoreHosts, cfg.HostFiles)
	}
	os.WriteFile(p, []byte("host_files = \"hosts/a.nix\"\n"), 0o644)
	if _, err := loadConfig(p); err == nil || !strings.Contains(err.Error(), "host_files") {
		t.Errorf("host_files without *: err = %v", err)
	}

	for _, good := range []string{"target-", "deployed/", "hm.", "t"} {
		os.WriteFile(p, []byte(fmt.Sprintf("target_prefix = %q\n", good)), 0o644)
		if cfg, err := loadConfig(p); err != nil || cfg.TargetPrefix != good {
			t.Errorf("target_prefix %q: %v, %q", good, err, cfg.TargetPrefix)
		}
	}
}

func TestExpandHome(t *testing.T) {
	home, _ := os.UserHomeDir()
	for in, want := range map[string]string{
		"~":       home,
		"~/x":     filepath.Join(home, "x"),
		"~user/x": "~user/x",
		"/abs":    "/abs",
		"rel":     "rel",
	} {
		if got := expandHome(in); got != want {
			t.Errorf("expandHome(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewTarget(t *testing.T) {
	cfg := Config{
		Repo:           "/local/hm",
		ConnectTimeout: 3,
		ForwardAgent:   true,
		TargetPrefix:   "deployed-",
		Hosts: map[string]HostConfig{
			"srv": {SSH: "root@srv", Repo: "~/etc/hm"},
			"abs": {Repo: "/opt/hm"},
		},
	}
	for _, c := range []struct {
		name string
		want Target
	}{
		{"me", Target{Name: "me", Local: true, SSH: "me", Repo: "/local/hm", Timeout: 3, Agent: true, Mark: "deployed-me"}},
		{"srv", Target{Name: "srv", SSH: "root@srv", Repo: "$HOME/etc/hm", Timeout: 3, Agent: true, Mark: "deployed-srv"}},
		{"abs", Target{Name: "abs", SSH: "abs", Repo: "/opt/hm", Timeout: 3, Agent: true, Mark: "deployed-abs"}},
		{"plain", Target{Name: "plain", SSH: "plain", Repo: "/local/hm", Timeout: 3, Agent: true, Mark: "deployed-plain"}},
	} {
		if got := newTarget(cfg, c.name, "me"); got != c.want {
			t.Errorf("newTarget(%s) = %+v, want %+v", c.name, got, c.want)
		}
	}
}

// The top-level repo is the default for every host; under the local home it
// means the same place under the host's home.
func TestNewTargetDefaultRepo(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	for _, c := range []struct{ repo, local, remote string }{
		{"/home/me/git/hm", "/home/me/git/hm", "$HOME/git/hm"},
		{"/home/me/src/hm", "/home/me/src/hm", "$HOME/src/hm"},
		{"/home/me", "/home/me", "$HOME"},
		{"/home/meta/hm", "/home/meta/hm", "/home/meta/hm"}, // not under /home/me
		{"/srv/hm", "/srv/hm", "/srv/hm"},
	} {
		cfg := Config{Repo: c.repo, Hosts: map[string]HostConfig{"own": {Repo: "~/other"}}}
		if got := newTarget(cfg, "me", "me").Repo; got != c.local {
			t.Errorf("repo %s: local %q, want %q", c.repo, got, c.local)
		}
		if got := newTarget(cfg, "srv", "me").Repo; got != c.remote {
			t.Errorf("repo %s: remote %q, want %q", c.repo, got, c.remote)
		}
		if got := newTarget(cfg, "own", "me").Repo; got != "$HOME/other" {
			t.Errorf("repo %s: host with its own repo got %q", c.repo, got)
		}
	}

	// end to end: ~ in the config file comes back as $HOME on other hosts
	p := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(p, []byte(`repo = "~/src/hm"`+"\n"), 0o644)
	cfg, err := loadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Repo != "/home/me/src/hm" {
		t.Errorf("local repo = %q", cfg.Repo)
	}
	if got := newTarget(cfg, "srv", "me").Repo; got != "$HOME/src/hm" {
		t.Errorf("remote repo = %q, want $HOME/src/hm", got)
	}
}

func TestTargetCommand(t *testing.T) {
	tg := Target{Name: "h", SSH: "u@h", Timeout: 7, Agent: true}
	args := func(agent bool) string { return strings.Join(tg.command(t.Context(), agent).Args, " ") }
	if got, want := args(true), "ssh -T -o BatchMode=yes -o ConnectTimeout=7 -A u@h sh -s"; got != want {
		t.Errorf("job command = %q, want %q", got, want)
	}
	if got := args(false); strings.Contains(got, "-A") {
		t.Errorf("probe command forwards the agent: %q", got)
	}
	tg.Agent = false
	if got := args(true); strings.Contains(got, "-A") {
		t.Errorf("agent forwarded although disabled: %q", got)
	}
	tg.Local = true
	if got := args(true); got != "sh -s" {
		t.Errorf("local command = %q", got)
	}
}

func TestTargetInteractive(t *testing.T) {
	tg := Target{Name: "h", SSH: "h", Repo: "$HOME/git/hm", Agent: true}
	cmd := tg.interactive(`cd "$R" && exec jjui`)
	if cmd.Args[0] != "ssh" || cmd.Args[1] != "-t" || cmd.Args[2] != "-A" || cmd.Args[3] != "h" {
		t.Errorf("args: %q", cmd.Args)
	}
	last := cmd.Args[len(cmd.Args)-1]
	if !strings.HasPrefix(last, "sh -c '") || !strings.Contains(last, `R="$HOME/git/hm"`) {
		t.Errorf("remote script: %q", last)
	}

	defer func() {
		if recover() == nil {
			t.Errorf("no panic on a single quote in a remote interactive script")
		}
	}()
	tg.interactive("echo 'x'")
}

func TestActionScript(t *testing.T) {
	s := actDeploy.script()
	if !strings.HasPrefix(s, "set -e\n") || !strings.Contains(s, `cd "$R"`) {
		t.Errorf("script lacks set -e or cd:\n%s", s)
	}
	var tasks []string
	for line := range strings.Lines(s) {
		if f, ok := strings.CutPrefix(strings.TrimSpace(line), "task "); ok {
			tasks = append(tasks, f)
		}
	}
	if !reflect.DeepEqual(tasks, actDeploy.Steps) {
		t.Errorf("tasks in order = %v, want %v", tasks, actDeploy.Steps)
	}
	if got := actDeploy.title(); got != "deploy (pull → bookmarks-sync → switch → push)" {
		t.Errorf("title = %q", got)
	}
	if got := actPush.title(); got != "push" {
		t.Errorf("title = %q", got)
	}
}

func TestSmallHelpers(t *testing.T) {
	if commits(1) != "1 commit" || commits(0) != "0 commits" || commits(3) != "3 commits" {
		t.Errorf("commits")
	}
	if short("abcdef123456") != "abcdef12" || short("abc") != "abc" {
		t.Errorf("short")
	}
	for _, c := range []struct {
		d    time.Duration
		want string
	}{{10 * time.Second, "just now"}, {5 * time.Minute, "5m ago"}, {30 * time.Hour, "30h ago"}, {72 * time.Hour, "3d ago"}} {
		if got := ago(time.Now().Add(-c.d)); got != c.want {
			t.Errorf("ago(%v) = %q, want %q", c.d, got, c.want)
		}
	}
	if ago(time.Time{}) != "—" {
		t.Errorf("ago(zero)")
	}
	if got := pad(stRed.Render("abc"), 5); ansi.StringWidth(got) != 5 || ansi.Strip(got) != "abc  " {
		t.Errorf("pad short: %q", got)
	}
	if got := ansi.Strip(pad("abcdefgh", 4)); got != "abc…" {
		t.Errorf("pad long: %q", got)
	}
	if pad("x", 0) != "" {
		t.Errorf("pad 0")
	}
}
