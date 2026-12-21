package main

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

const (
	idMain   = "aaaaaaaaaaaa"
	idTarget = "bbbbbbbbbbbb"
	idOther  = "cccccccccccc"
)

// testModel has three hosts: "ok" is in sync, "late" is two commits behind
// main, "work" is behind too but disabled. The local host is "ok".
func testModel() *model {
	m := newModel(Config{Hosts: map[string]HostConfig{"work": {Disabled: true}}})
	m.local = "ok"
	m.width, m.height = 100, 40
	main := Bookmark{Local: Commit{ID: idMain}, Origin: idMain}
	behind := []Commit{{ID: idMain, Desc: "two"}, {ID: idOther, Desc: "one"}}
	m.repo = &RepoState{
		Main: main,
		Hosts: map[string]*HostRef{
			"ok":   {Mark: "target-ok", HasMark: true, Target: main},
			"late": {Mark: "target-late", HasMark: true, Target: Bookmark{Local: Commit{ID: idTarget}, Origin: idTarget}, Missing: behind},
			"work": {Mark: "target-work", HasMark: true, Target: Bookmark{Local: Commit{ID: idTarget}, Origin: idTarget}, Missing: behind},
		},
	}
	m.hosts = hostList(m.repo, m.local)
	clean := Probe{Done: true, HasRepo: true, Parent: idMain, Rel: Relation{Known: true}}
	m.probes["ok"] = clean
	return m
}

func TestInSyncAndHealth(t *testing.T) {
	green, yellow, red, dim := stGreen.Render("●"), stYellow.Render("●"), stRed.Render("●"), stDim.Render("●")
	if green == yellow || yellow == red || red == dim {
		t.Fatal("styles render without colour; the glyphs cannot be told apart")
	}
	for _, c := range []struct {
		name  string
		setup func(m *model)
		sync  bool
		glyph string
	}{
		{"in sync", func(m *model) {}, true, green},
		{"checkout on target, target is main", func(m *model) {
			p := m.probes["ok"]
			p.Parent = idMain
			m.probes["ok"] = p
		}, true, green},
		{"not probed", func(m *model) { delete(m.probes, "ok") }, false, dim},
		{"probe running", func(m *model) { m.probes["ok"] = Probe{} }, false, dim},
		{"dirty", func(m *model) { p := m.probes["ok"]; p.Dirty = true; m.probes["ok"] = p }, false, yellow},
		{"no repo", func(m *model) { p := m.probes["ok"]; p.HasRepo = false; m.probes["ok"] = p }, false, yellow},
		{"work on top of main", func(m *model) {
			p := m.probes["ok"]
			p.Parent, p.Rel = idOther, Relation{Known: true, Ahead: 1}
			m.probes["ok"] = p
		}, false, yellow},
		{"target not pushed", func(m *model) { m.repo.Hosts["ok"].Target.Origin = idOther }, false, yellow},
		{"no bookmark", func(m *model) { m.repo.Hosts["ok"].HasMark = false }, false, yellow},
		{"unreachable", func(m *model) { m.probes["ok"] = Probe{Done: true, Err: "timed out"} }, false, red},
		{"conflict", func(m *model) { p := m.probes["ok"]; p.Conflict = true; m.probes["ok"] = p }, false, red},
		{"diverged", func(m *model) { m.repo.Hosts["ok"].Ahead = 1 }, false, red},
		{"disabled", func(m *model) { m.cfg.Hosts["ok"] = HostConfig{Disabled: true} }, true, stDim.Render("○")},
	} {
		m := testModel()
		c.setup(m)
		if got := m.inSync("ok"); got != c.sync {
			t.Errorf("%s: inSync = %v, want %v", c.name, got, c.sync)
		}
		if got := m.health("ok"); got != c.glyph {
			t.Errorf("%s: health = %q, want %q", c.name, got, c.glyph)
		}
	}
	if m := testModel(); m.inSync("nosuchhost") {
		t.Errorf("unknown host in sync")
	}
}

func TestHints(t *testing.T) {
	// "late": target 2 behind main; the checkout varies.
	for _, c := range []struct {
		name string
		rel  Relation
		want string
	}{
		{"unknown commit", Relation{}, "unknown here"},
		{"ahead of main", Relation{Known: true, Ahead: 1}, "ahead of main by 1 commit"},
		{"side branch", Relation{Known: true, Ahead: 2, Behind: 1}, "side branch"},
		{"switched or pulled, bookmark not moved", Relation{Known: true, Behind: 1}, "1 commit checked out that are newer"},
		{"older than target", Relation{Known: true, Behind: 3}, "go back in time"},
	} {
		m := testModel()
		p := Probe{Done: true, HasRepo: true, Parent: idOther, Rel: c.rel}
		got := strings.Join(m.hints("late", m.repo.Hosts["late"], p, true), "\n")
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: hints lack %q:\n%s", c.name, c.want, got)
		}
		if !strings.Contains(got, "2 commits on main not deployed to late yet") {
			t.Errorf("%s: hints lack the deploy hint:\n%s", c.name, got)
		}
	}

	m := testModel()
	if h := m.hints("ok", m.repo.Hosts["ok"], m.probes["ok"], true); len(h) != 0 {
		t.Errorf("hints for a host in sync: %q", h)
	}
	// checkout on its own target: nothing to say about the checkout
	p := Probe{Done: true, HasRepo: true, Parent: idTarget, Rel: Relation{Known: true, Behind: 2}}
	if h := m.hints("late", m.repo.Hosts["late"], p, true); len(h) != 1 {
		t.Errorf("checkout on target: %q", h)
	}
	ref := m.repo.Hosts["ok"]
	ref.Target.Origin = idOther
	ref.Ahead = 1
	got := strings.Join(m.hints("ok", ref, m.probes["ok"], true), "\n")
	for _, want := range []string{"never made it into main", "points somewhere else here than on origin"} {
		if !strings.Contains(got, want) {
			t.Errorf("hints lack %q:\n%s", want, got)
		}
	}
}

func TestInfoLinesInSync(t *testing.T) {
	m := testModel()
	got := strings.Join(m.infoLines("ok"), "\n")
	if !strings.Contains(got, "ok is up to date with main") {
		t.Errorf("in-sync host shows no cat:\n%s", got)
	}
	got = strings.Join(m.infoLines("late"), "\n")
	if strings.Contains(got, "up to date") || !strings.Contains(got, "2 commits on main, not deployed to late yet") {
		t.Errorf("late host:\n%s", got)
	}
}

func press(s string) tea.KeyPressMsg {
	switch s {
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	}
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

func marked(m *model) []string {
	var hs []string
	for _, h := range m.hosts {
		if m.marked[h] {
			hs = append(hs, h)
		}
	}
	return hs
}

func TestKeysMarking(t *testing.T) {
	m := testModel()
	if got, want := m.hosts, []string{"ok", "late", "work"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("hosts = %v, want %v", got, want)
	}
	if got := m.chosen(); !reflect.DeepEqual(got, []string{"ok"}) {
		t.Errorf("chosen without marks = %v, want the selected host", got)
	}

	m.handleKey(press("space"))
	if got := marked(m); !reflect.DeepEqual(got, []string{"ok"}) || m.selected() != "late" {
		t.Errorf("after space: marked %v, selected %q", got, m.selected())
	}
	m.handleKey(press("k"))
	m.handleKey(press("space")) // unmark
	if got := marked(m); len(got) != 0 {
		t.Errorf("after second space: marked %v", got)
	}

	m.handleKey(press("a"))
	if got := marked(m); !reflect.DeepEqual(got, []string{"late"}) {
		t.Errorf("mark behind = %v, want [late] (work is disabled)", got)
	}
	if got := m.chosen(); !reflect.DeepEqual(got, []string{"late"}) {
		t.Errorf("chosen with marks = %v", got)
	}
	m.handleKey(press("esc"))
	if got := marked(m); len(got) != 0 {
		t.Errorf("after esc: marked %v", got)
	}

	// cursor stays inside the list
	for range 5 {
		m.handleKey(press("j"))
	}
	if m.selected() != "work" {
		t.Errorf("selected after many j = %q", m.selected())
	}
	for range 5 {
		m.handleKey(press("k"))
	}
	if m.selected() != "ok" {
		t.Errorf("selected after many k = %q", m.selected())
	}
}

func TestKeysConfirm(t *testing.T) {
	m := testModel()
	// deploy asks first, and "n" cancels without starting a job
	m.handleKey(press("d"))
	if m.confirm == nil || m.confirm.action.Name != "deploy" || !reflect.DeepEqual(m.confirm.hosts, []string{"ok"}) {
		t.Fatalf("deploy did not ask: %+v", m.confirm)
	}
	m.handleKey(press("n"))
	if m.confirm != nil || len(m.jobs) != 0 || !strings.Contains(m.status, "deploy cancelled") {
		t.Errorf("after n: confirm %+v, jobs %d, status %q", m.confirm, len(m.jobs), m.status)
	}

	// an action without Confirm still asks when it goes to several hosts
	m.marked["ok"], m.marked["late"] = true, true
	m.handleKey(press("f"))
	if m.confirm == nil || m.confirm.action.Name != "fetch" || len(m.confirm.hosts) != 2 {
		t.Errorf("fetch on two hosts did not ask: %+v", m.confirm)
	}
}

func TestStartSkipsDisabledAndBusy(t *testing.T) {
	m := testModel()
	m.jobs[7] = &Job{ID: 7, Host: "late", Running: true}
	m.lastJob["late"] = 7
	m.start(actFetch, []string{"late", "work"})
	if len(m.jobs) != 1 {
		t.Errorf("jobs started on a busy or disabled host: %d", len(m.jobs))
	}
	if !m.statusErr || !strings.Contains(m.status, "skipped late, work") {
		t.Errorf("status = %q", m.status)
	}
}
