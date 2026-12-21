package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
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

	st, err := loadRepo(dir, defaultConfig())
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

	st, err := loadRepo(dir, defaultConfig())
	if err != nil {
		t.Fatalf("loadRepo: %v", err)
	}
	old := st.Hosts["old"]
	if old == nil || !old.HasMark || !old.Target.Pushed() || len(old.Missing) != 0 {
		t.Errorf("old after tracking: %+v", old)
	}
}

// jjOut runs jj in dir and returns its trimmed output.
func jjOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := jj(t.Context(), dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

func commitID(t *testing.T, dir, rev string) string {
	t.Helper()
	return jjOut(t, dir, "log", "--no-graph", "-r", rev, "-T", "commit_id.short(12)")
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// herdClone builds this history on origin and returns a clone that tracks
// all its bookmarks, as a host that has been in use for a while:
//
//	c3        main, target-sync
//	c2 side   target-div (side is on c2, not in main)
//	c1        target-behind
func herdClone(t *testing.T) string {
	isolateJJ(t)
	base := t.TempDir()
	up := filepath.Join(base, "up")
	run(t, base, "jj", "git", "init", "--colocate", "up")
	os.MkdirAll(filepath.Join(up, "hosts"), 0o755)
	for _, h := range []string{"sync", "behind", "div", "fresh"} {
		writeFile(t, filepath.Join(up, "hosts"), h+".nix", "{}\n")
	}
	run(t, up, "jj", "commit", "-m", "c1")
	run(t, up, "jj", "bookmark", "create", "target-behind", "-r", "@-")
	writeFile(t, up, "f", "2\n")
	run(t, up, "jj", "commit", "-m", "c2")
	run(t, up, "jj", "bookmark", "create", "c2", "-r", "@-")
	writeFile(t, up, "f", "3\n")
	run(t, up, "jj", "commit", "-m", "c3")
	run(t, up, "jj", "bookmark", "create", "main", "target-sync", "-r", "@-")
	run(t, up, "jj", "new", "c2")
	writeFile(t, up, "g", "side\n")
	run(t, up, "jj", "commit", "-m", "side")
	run(t, up, "jj", "bookmark", "create", "target-div", "-r", "@-")
	run(t, up, "jj", "bookmark", "delete", "c2")
	run(t, base, "git", "clone", "-q", "--bare", filepath.Join(up, ".git"), "origin.git")
	run(t, base, "jj", "git", "clone", "origin.git", "clone")
	dir := filepath.Join(base, "clone")
	run(t, dir, "jj", "bookmark", "track", "glob:*", "--remote", "origin")
	run(t, dir, "jj", "new", "main") // as task pull leaves it
	return dir
}

func TestLoadRepoStates(t *testing.T) {
	dir := herdClone(t)
	st, err := loadRepo(dir, defaultConfig())
	if err != nil {
		t.Fatalf("loadRepo: %v", err)
	}
	if !st.Main.Pushed() || st.Main.Local.Desc != "c3" {
		t.Errorf("main: %+v", st.Main)
	}
	if st.Dirty || st.Conflict || len(st.Parents) != 1 || st.Parents[0] != st.Main.Local.ID {
		t.Errorf("working copy: dirty=%v conflict=%v parents=%v", st.Dirty, st.Conflict, st.Parents)
	}
	// @ is an empty child of main, so side is the only non-empty head
	if st.Heads != 1 {
		t.Errorf("heads = %d, want 1", st.Heads)
	}
	if got, want := hostList(st, "sync"), []string{"sync", "behind", "div", "fresh"}; !reflect.DeepEqual(got, want) {
		t.Errorf("hosts = %v, want %v", got, want)
	}

	sync := st.Hosts["sync"]
	if !sync.HasMark || len(sync.Missing) != 0 || sync.Ahead != 0 || !sync.Target.Pushed() {
		t.Errorf("sync: %+v", sync)
	}

	behind := st.Hosts["behind"]
	var descs []string
	for _, c := range behind.Missing {
		descs = append(descs, c.Desc)
	}
	if !reflect.DeepEqual(descs, []string{"c3", "c2"}) || behind.Ahead != 0 {
		t.Errorf("behind: missing %v ahead %d, want [c3 c2] and 0", descs, behind.Ahead)
	}
	if behind.Missing[0].Time.IsZero() || len(behind.Missing[0].Change) != 8 {
		t.Errorf("behind: commit not parsed fully: %+v", behind.Missing[0])
	}

	div := st.Hosts["div"]
	if div.Ahead != 1 || len(div.Missing) != 1 || div.Target.Local.Desc != "side" {
		t.Errorf("div: ahead %d missing %d target %q, want 1, 1, side", div.Ahead, len(div.Missing), div.Target.Local.Desc)
	}

	if fresh := st.Hosts["fresh"]; fresh.HasMark || fresh.Target.Origin != "" {
		t.Errorf("fresh: %+v", fresh)
	}
}

func TestLoadRepoLocalChanges(t *testing.T) {
	dir := herdClone(t)
	// moved here, not pushed yet
	run(t, dir, "jj", "bookmark", "set", "target-behind", "-r", "main")
	// created here, never pushed
	run(t, dir, "jj", "bookmark", "create", "target-fresh", "-r", "main")
	writeFile(t, dir, "new", "x\n")

	st, err := loadRepo(dir, defaultConfig())
	if err != nil {
		t.Fatalf("loadRepo: %v", err)
	}
	if !st.Dirty {
		t.Errorf("working copy with a new file not dirty")
	}
	b := st.Hosts["behind"]
	if !b.HasMark || len(b.Missing) != 0 || b.Target.Pushed() || b.Target.Origin == "" {
		t.Errorf("behind after local move: %+v", b)
	}
	f := st.Hosts["fresh"]
	if !f.HasMark || f.Target.Origin != "" || f.Target.Pushed() {
		t.Errorf("fresh after local create: %+v", f)
	}
	m := &model{repo: st}
	if got := ansi.Strip(m.targetCell(f)); got != "✓ main ⇡new" {
		t.Errorf("targetCell(fresh) = %q", got)
	}
	if got := ansi.Strip(m.targetCell(b)); got != "✓ main ⇡" {
		t.Errorf("targetCell(behind) = %q", got)
	}
}

func TestLoadRepoConflict(t *testing.T) {
	dir := herdClone(t)
	// f is 3 on main; change it on top of side (where it is 2) and merge.
	run(t, dir, "jj", "new", "target-div")
	writeFile(t, dir, "f", "other\n")
	run(t, dir, "jj", "new", "@", "main")
	st, err := loadRepo(dir, defaultConfig())
	if err != nil {
		t.Fatalf("loadRepo: %v", err)
	}
	if !st.Conflict || len(st.Parents) != 2 {
		t.Errorf("conflict=%v parents=%v, want a conflicted merge", st.Conflict, st.Parents)
	}
}

func TestLoadRepoNotARepo(t *testing.T) {
	isolateJJ(t)
	if _, err := loadRepo(t.TempDir(), defaultConfig()); err == nil {
		t.Errorf("loadRepo outside a repository: no error")
	}
}

func TestLoadRepoCustomPrefix(t *testing.T) {
	dir := herdClone(t)
	run(t, dir, "jj", "bookmark", "create", "deployed-sync", "-r", "main")

	cfg := defaultConfig()
	cfg.TargetPrefix = "deployed-"
	st, err := loadRepo(dir, cfg)
	if err != nil {
		t.Fatalf("loadRepo: %v", err)
	}
	// target-* are ordinary bookmarks now; the hosts come from deployed-sync
	// and hosts/*.nix
	if got, want := hostList(st, ""), []string{"behind", "div", "fresh", "sync"}; !reflect.DeepEqual(got, want) {
		t.Errorf("hosts = %v, want %v", got, want)
	}
	sync := st.Hosts["sync"]
	if !sync.HasMark || sync.Mark != "deployed-sync" || len(sync.Missing) != 0 || sync.Target.Origin != "" {
		t.Errorf("sync: %+v", sync)
	}
	behind := st.Hosts["behind"]
	if behind.HasMark || behind.Mark != "deployed-behind" {
		t.Errorf("behind: %+v", behind)
	}
	m := &model{repo: st}
	hint := strings.Join(m.hints("behind", behind, Probe{}, false), "\n")
	if !strings.Contains(hint, "jj bookmark create deployed-behind -r main") {
		t.Errorf("hint does not use the prefix:\n%s", hint)
	}
}

func TestLoadRepoHostSources(t *testing.T) {
	dir := herdClone(t)
	// a layout without hosts/*.nix: one directory per host
	for _, h := range []string{"m1", "m2"} {
		os.MkdirAll(filepath.Join(dir, "machines", h), 0o755)
		writeFile(t, filepath.Join(dir, "machines", h), "home.nix", "{}\n")
	}
	cfg := defaultConfig()
	cfg.HostFiles = "machines/*/home.nix"
	cfg.IgnoreHosts = []string{"div", "m2"} // a retired host's bookmark, and a file
	cfg.Hosts = map[string]HostConfig{"cfgonly": {SSH: "x"}, "bad name": {}}

	st, err := loadRepo(dir, cfg)
	if err != nil {
		t.Fatalf("loadRepo: %v", err)
	}
	// bookmarks: sync, behind (div ignored); files: m1 (m2 ignored; hosts/*.nix
	// no longer counts, so fresh is gone); config: cfgonly
	if got, want := hostList(st, ""), []string{"behind", "cfgonly", "m1", "sync"}; !reflect.DeepEqual(got, want) {
		t.Errorf("hosts = %v, want %v", got, want)
	}
	if c := st.Hosts["cfgonly"]; c.HasMark || c.Mark != "target-cfgonly" {
		t.Errorf("cfgonly: %+v", c)
	}

	cfg.HostFiles = ""
	cfg.Hosts = nil
	cfg.IgnoreHosts = nil
	st, err = loadRepo(dir, cfg)
	if err != nil {
		t.Fatalf("loadRepo: %v", err)
	}
	if got, want := hostList(st, ""), []string{"behind", "div", "sync"}; !reflect.DeepEqual(got, want) {
		t.Errorf("bookmarks only: hosts = %v, want %v", got, want)
	}
}

func TestRelate(t *testing.T) {
	dir := herdClone(t)
	if r := relate(dir, ""); r.Known {
		t.Errorf("relate(\"\") = %+v", r)
	}
	if r := relate(dir, "0123456789ab"); r.Known {
		t.Errorf("relate(unknown) = %+v", r)
	}
	if r := relate(dir, commitID(t, dir, "main")); !r.Known || r.Ahead != 0 || r.Behind != 0 {
		t.Errorf("relate(main) = %+v", r)
	}
	if r := relate(dir, commitID(t, dir, "target-behind")); r.Behind != 2 || r.Ahead != 0 {
		t.Errorf("relate(target-behind) = %+v", r)
	}
	r := relate(dir, commitID(t, dir, "target-div"))
	if !r.Known || r.Ahead != 1 || r.Behind != 1 || len(r.New) != 1 || r.New[0].Desc != "side" {
		t.Errorf("relate(target-div) = %+v", r)
	}
}

// TestProbeLocal runs the probe script locally against a fake home-manager
// profile and the clone.
func TestProbeLocal(t *testing.T) {
	dir := herdClone(t)
	home := t.TempDir()
	prof := filepath.Join(home, ".local/state/nix/profiles")
	os.MkdirAll(prof, 0o755)
	if err := os.Symlink("home-manager-42-link", filepath.Join(prof, "home-manager")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)

	tg := Target{Name: "me", Local: true, Repo: dir, Timeout: 5}
	p := probe(tg, dir)
	if p.Err != "" || !p.Done {
		t.Fatalf("probe: %+v", p)
	}
	if p.Gen != 42 || !p.HasRepo || p.Dirty || p.Conflict {
		t.Errorf("probe: %+v", p)
	}
	if p.Parent != commitID(t, dir, "main") || !p.Rel.Known || p.Rel.Behind != 0 {
		t.Errorf("probe parent %q rel %+v, want main", p.Parent, p.Rel)
	}

	tg.Repo = filepath.Join(home, "nope")
	if p := probe(tg, dir); p.Err != "" || p.HasRepo || p.Gen != 42 {
		t.Errorf("probe without repository: %+v", p)
	}
}

func TestRunJobLocal(t *testing.T) {
	collect := func(script string) ([]string, error) {
		events := make(chan any, 100)
		tg := Target{Name: "me", Local: true, Repo: t.TempDir(), Mark: "deployed-me"}
		go runJob(t.Context(), 1, tg, script, events)
		var lines []string
		for ev := range events {
			switch ev := ev.(type) {
			case jobLineMsg:
				lines = append(lines, ev.line)
			case jobDoneMsg:
				return lines, ev.err
			}
		}
		return nil, nil
	}

	lines, err := collect("cd \"$R\"\necho one\nprintf '10%%\\r100%%\\n'\necho err >&2\nsh -c 'echo \"$SCHAEFER_TARGET\"'\n")
	if err != nil {
		t.Errorf("job failed: %v", err)
	}
	// SCHAEFER_TARGET is exported, so task (a child process) sees it
	if want := []string{"one", "100%", "err", "deployed-me"}; !reflect.DeepEqual(lines, want) {
		t.Errorf("lines = %q, want %q", lines, want)
	}

	// set -e in an action stops at the first failing step
	a := Action{Name: "t", Steps: []string{"a", "b"}}
	script := "task() { echo \"ran $1\"; [ \"$1\" != a ]; }\n" + a.script()
	lines, err = collect(script)
	if err == nil {
		t.Errorf("failing step: no error")
	}
	if got := strings.Join(lines, "\n"); !strings.Contains(got, "ran a") || strings.Contains(got, "ran b") {
		t.Errorf("output after failing step:\n%s", got)
	}
}
