package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
)

const maxJobLines = 5000

type pane int

const (
	paneInfo pane = iota
	paneLog
)

// Job is one Action running (or having run) on one host.
type Job struct {
	ID       int
	Host     string
	Action   Action
	Lines    []string
	Running  bool
	Err      error
	Start    time.Time
	End      time.Time
	cancel   context.CancelFunc
	isRemote bool
}

type pending struct {
	action Action
	hosts  []string
}

type model struct {
	cfg     Config
	local   string
	repoDir string

	repo        *RepoState
	repoErr     error
	repoLoading bool
	reloadAgain bool
	hosts       []string

	probes    map[string]Probe
	probing   map[string]bool
	lastProbe time.Time

	jobs    map[int]*Job
	lastJob map[string]int
	nextID  int
	events  chan any

	cursor int
	marked map[string]bool
	pane   pane
	vp     viewport.Model
	spin   spinner.Model
	spinOn bool
	help   help.Model
	keys   keyMap

	confirm   *pending
	status    string
	statusErr bool
	width     int
	height    int
}

type repoMsg struct {
	st   *RepoState
	err  error
	rels map[string]Relation
}

type probeMsg struct {
	host string
	p    Probe
}

type tickMsg time.Time

type execDoneMsg struct {
	host string
	what string
	err  error
}

type fetchedMsg struct{ err error }

func newModel(cfg Config) *model {
	m := &model{
		cfg:     cfg,
		local:   shortHostname(),
		repoDir: cfg.Repo,
		probes:  map[string]Probe{},
		probing: map[string]bool{},
		jobs:    map[int]*Job{},
		lastJob: map[string]int{},
		marked:  map[string]bool{},
		events:  make(chan any, 256),
		vp:      viewport.New(),
		spin:    spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(stYellow)),
		help:    help.New(),
		keys:    defaultKeys(),
	}
	m.help.Styles.ShortKey = stKey
	m.help.Styles.FullKey = stKey
	return m
}

func (m *model) Init() tea.Cmd {
	m.repoLoading = true
	return tea.Batch(m.loadRepoCmd(), m.waitEvent(), tick(), m.spinCmd())
}

func tick() tea.Cmd {
	return tea.Tick(10*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) waitEvent() tea.Cmd {
	return func() tea.Msg { return <-m.events }
}

func (m *model) loadRepoCmd() tea.Cmd {
	dir := m.repoDir
	parents := map[string]string{}
	for h, p := range m.probes {
		if p.Parent != "" {
			parents[h] = p.Parent
		}
	}
	return func() tea.Msg {
		st, err := loadRepo(dir, m.cfg.TargetPrefix)
		rels := map[string]Relation{}
		if err == nil {
			for h, id := range parents {
				rels[h] = relate(dir, id)
			}
		}
		return repoMsg{st, err, rels}
	}
}

func (m *model) reloadRepo() tea.Cmd {
	if m.repoLoading {
		m.reloadAgain = true
		return nil
	}
	m.repoLoading = true
	return tea.Batch(m.loadRepoCmd(), m.spinCmd())
}

func (m *model) target(host string) Target { return newTarget(m.cfg, host, m.local) }

func (m *model) probeCmd(host string) tea.Cmd {
	if m.probing[host] {
		return nil
	}
	if m.cfg.host(host).Disabled {
		m.probes[host] = Probe{Done: true, Err: "disabled in config", At: time.Now()}
		return nil
	}
	m.probing[host] = true
	t, dir := m.target(host), m.repoDir
	return tea.Batch(func() tea.Msg { return probeMsg{host, probe(t, dir)} }, m.spinCmd())
}

func (m *model) probeAll() tea.Cmd {
	m.lastProbe = time.Now()
	var cmds []tea.Cmd
	for _, h := range m.hosts {
		cmds = append(cmds, m.probeCmd(h))
	}
	return tea.Batch(cmds...)
}

func (m *model) busy() bool {
	if m.repoLoading || len(m.probing) > 0 {
		return true
	}
	for _, j := range m.jobs {
		if j.Running {
			return true
		}
	}
	return false
}

// spinCmd starts the spinner if it is not already ticking; it stops by
// itself once nothing is busy.
func (m *model) spinCmd() tea.Cmd {
	if m.spinOn {
		return nil
	}
	m.spinOn = true
	return m.spin.Tick
}

func (m *model) selected() string {
	if m.cursor < 0 || m.cursor >= len(m.hosts) {
		return ""
	}
	return m.hosts[m.cursor]
}

func (m *model) setStatus(err bool, format string, args ...any) {
	m.status = time.Now().Format("15:04:05 ") + fmt.Sprintf(format, args...)
	m.statusErr = err
}

// chosen returns the marked hosts, or the selected one if none is marked.
func (m *model) chosen() []string {
	var hs []string
	for _, h := range m.hosts {
		if m.marked[h] {
			hs = append(hs, h)
		}
	}
	if len(hs) == 0 && m.selected() != "" {
		hs = []string{m.selected()}
	}
	return hs
}

func (m *model) running(host string) bool {
	j, ok := m.jobs[m.lastJob[host]]
	return ok && j.Running
}

func (m *model) request(a Action) tea.Cmd {
	hosts := m.chosen()
	if len(hosts) == 0 {
		return nil
	}
	if a.Confirm || len(hosts) > 1 {
		m.confirm = &pending{a, hosts}
		return nil
	}
	return m.start(a, hosts)
}

func (m *model) start(a Action, hosts []string) tea.Cmd {
	var started, skipped []string
	for _, h := range hosts {
		if m.running(h) || m.cfg.host(h).Disabled {
			skipped = append(skipped, h)
			continue
		}
		m.nextID++
		ctx, cancel := context.WithCancel(context.Background())
		j := &Job{ID: m.nextID, Host: h, Action: a, Running: true, Start: time.Now(), cancel: cancel, isRemote: h != m.local}
		j.Lines = []string{stDim.Render(fmt.Sprintf("%s  %s on %s", j.Start.Format("15:04:05"), a.title(), h))}
		m.jobs[j.ID] = j
		m.lastJob[h] = j.ID
		go runJob(ctx, j.ID, m.target(h), a.script(), m.events)
		started = append(started, h)
	}
	if len(started) > 0 {
		m.setStatus(false, "%s started on %s", a.Name, strings.Join(started, ", "))
		if len(started) == 1 {
			m.cursorTo(started[0])
		}
		m.pane = paneLog
		m.syncPane(true)
	}
	if len(skipped) > 0 {
		m.setStatus(true, "%s: skipped %s (busy or disabled)", a.Name, strings.Join(skipped, ", "))
	}
	// Marks stay, so the next action can go to the same hosts; esc clears them.
	return m.spinCmd()
}

func (m *model) cursorTo(host string) {
	for i, h := range m.hosts {
		if h == host {
			m.cursor = i
		}
	}
}

func (m *model) execOn(host, what, script string) tea.Cmd {
	t := m.target(host)
	var cmd *exec.Cmd
	if script == "" { // a shell in the repository
		if t.Local {
			sh := os.Getenv("SHELL")
			if sh == "" {
				sh = "sh"
			}
			cmd = exec.Command(sh)
			cmd.Dir = m.repoDir
		} else {
			cmd = t.interactive(`cd "$R" && exec "${SHELL:-sh}" -l`)
		}
	} else {
		cmd = t.interactive(script)
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return execDoneMsg{host, what, err} })
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.help.SetWidth(msg.Width)
		m.syncPane(false)

	case tea.KeyPressMsg:
		return m, m.handleKey(msg)

	case tickMsg:
		cmds := []tea.Cmd{tick(), m.reloadRepo()}
		if iv := m.cfg.ProbeInterval; iv > 0 && time.Since(m.lastProbe) > time.Duration(iv)*time.Minute {
			cmds = append(cmds, m.probeAll())
		}
		return m, tea.Batch(cmds...)

	case repoMsg:
		m.repoLoading = false
		var cmds []tea.Cmd
		if msg.err != nil {
			m.repoErr = msg.err
		} else {
			first := m.repo == nil
			m.repo, m.repoErr = msg.st, nil
			sel := m.selected()
			m.hosts = hostList(msg.st, m.local)
			m.cursor = 0
			m.cursorTo(sel)
			for h, r := range msg.rels {
				if p, ok := m.probes[h]; ok {
					p.Rel = r
					m.probes[h] = p
				}
			}
			if first {
				cmds = append(cmds, m.probeAll())
			}
		}
		if m.reloadAgain {
			m.reloadAgain = false
			cmds = append(cmds, m.reloadRepo())
		}
		m.syncPane(false)
		return m, tea.Batch(cmds...)

	case probeMsg:
		delete(m.probing, msg.host)
		m.probes[msg.host] = msg.p
		m.syncPane(false)

	case jobLineMsg:
		if j := m.jobs[msg.id]; j != nil {
			j.Lines = append(j.Lines, msg.line)
			if len(j.Lines) > maxJobLines {
				j.Lines = j.Lines[len(j.Lines)-maxJobLines:]
			}
			if j.Host == m.selected() {
				m.syncPane(false)
			}
		}
		return m, m.waitEvent()

	case jobDoneMsg:
		cmds := []tea.Cmd{m.waitEvent()}
		if j := m.jobs[msg.id]; j != nil {
			j.Running, j.Err, j.End = false, msg.err, time.Now()
			took := j.End.Sub(j.Start).Round(time.Second)
			if msg.err != nil {
				j.Lines = append(j.Lines, stRed.Render(fmt.Sprintf("✗ %s failed after %s: %v", j.Action.Name, took, msg.err)))
				m.setStatus(true, "%s on %s failed: %v", j.Action.Name, j.Host, msg.err)
			} else {
				j.Lines = append(j.Lines, stGreen.Render(fmt.Sprintf("✓ %s done in %s", j.Action.Name, took)))
				m.setStatus(false, "%s on %s done in %s", j.Action.Name, j.Host, took)
			}
			m.syncPane(false)
			cmds = append(cmds, m.probeCmd(j.Host))
			if j.isRemote && j.Action.Pushes && msg.err == nil {
				dir := m.repoDir
				cmds = append(cmds, func() tea.Msg { return fetchedMsg{fetch(dir)} })
			} else {
				cmds = append(cmds, m.reloadRepo())
			}
		}
		return m, tea.Batch(cmds...)

	case fetchedMsg:
		if msg.err != nil {
			m.setStatus(true, "local fetch failed: %v", msg.err)
		}
		return m, m.reloadRepo()

	case execDoneMsg:
		if msg.err != nil {
			m.setStatus(true, "%s on %s: %v", msg.what, msg.host, msg.err)
		}
		return m, tea.Batch(m.reloadRepo(), m.probeCmd(msg.host))

	case spinner.TickMsg:
		if !m.busy() {
			m.spinOn = false
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	k := m.keys
	if m.confirm != nil {
		c := m.confirm
		m.confirm = nil
		if key.Matches(msg, k.Yes) {
			return m.start(c.action, c.hosts)
		}
		m.setStatus(false, "%s cancelled", c.action.Name)
		return nil
	}

	host := m.selected()
	switch {
	case key.Matches(msg, k.Quit):
		for _, j := range m.jobs {
			if j.Running {
				j.cancel()
			}
		}
		return tea.Quit
	case key.Matches(msg, k.Up):
		if m.cursor > 0 {
			m.cursor--
			m.syncPane(true)
		}
	case key.Matches(msg, k.Down):
		if m.cursor < len(m.hosts)-1 {
			m.cursor++
			m.syncPane(true)
		}
	case key.Matches(msg, k.Mark):
		if host != "" {
			m.marked[host] = !m.marked[host]
			if !m.marked[host] {
				delete(m.marked, host)
			}
			if m.cursor < len(m.hosts)-1 {
				m.cursor++
				m.syncPane(true)
			}
		}
	case key.Matches(msg, k.MarkBehind):
		clear(m.marked)
		if m.repo != nil {
			for _, h := range m.hosts {
				if r := m.repo.Hosts[h]; r != nil && len(r.Missing) > 0 && !m.cfg.host(h).Disabled {
					m.marked[h] = true
				}
			}
		}
	case key.Matches(msg, k.Escape):
		clear(m.marked)
	case key.Matches(msg, k.Pane):
		if m.pane == paneInfo {
			m.pane = paneLog
		} else {
			m.pane = paneInfo
		}
		m.syncPane(true)
	case key.Matches(msg, k.PageUp):
		m.vp.HalfPageUp()
	case key.Matches(msg, k.PageDown):
		m.vp.HalfPageDown()
	case key.Matches(msg, k.Refresh):
		m.setStatus(false, "refreshing")
		return tea.Batch(m.reloadRepo(), m.probeAll())
	case key.Matches(msg, k.Fetch):
		return m.request(actFetch)
	case key.Matches(msg, k.Pull):
		return m.request(actPull)
	case key.Matches(msg, k.Sync):
		return m.request(actSync)
	case key.Matches(msg, k.Switch):
		return m.request(actSwitch)
	case key.Matches(msg, k.Push):
		return m.request(actPush)
	case key.Matches(msg, k.Deploy):
		return m.request(actDeploy)
	case key.Matches(msg, k.Cancel):
		if j, ok := m.jobs[m.lastJob[host]]; ok && j.Running {
			j.cancel()
			m.setStatus(false, "cancelling %s on %s", j.Action.Name, host)
		}
	case key.Matches(msg, k.Commit):
		if host != "" {
			return m.execOn(host, "commit", `cd "$R" && task commit`)
		}
	case key.Matches(msg, k.Shell):
		if host != "" {
			return m.execOn(host, "shell", "")
		}
	case key.Matches(msg, k.JJUI):
		if host != "" {
			return m.execOn(host, "jjui", `cd "$R" && exec jjui`)
		}
	case key.Matches(msg, k.Help):
		m.help.ShowAll = !m.help.ShowAll
		m.syncPane(false)
	}
	return nil
}
