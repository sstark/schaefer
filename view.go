package main

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Basic ANSI colours, so the terminal's own palette (stylix) applies.
var (
	stRed    = lipgloss.NewStyle().Foreground(lipgloss.Red)
	stGreen  = lipgloss.NewStyle().Foreground(lipgloss.Green)
	stYellow = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	stBlue   = lipgloss.NewStyle().Foreground(lipgloss.Blue)
	stCyan   = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
	stMag    = lipgloss.NewStyle().Foreground(lipgloss.Magenta)
	stDim    = lipgloss.NewStyle().Foreground(lipgloss.BrightBlack)
	stBold   = lipgloss.NewStyle().Bold(true)
	stKey    = lipgloss.NewStyle().Foreground(lipgloss.Blue).Bold(true)
	stTitle  = lipgloss.NewStyle().Foreground(lipgloss.Black).Background(lipgloss.Green).Bold(true).Padding(0, 1)
	stHead   = lipgloss.NewStyle().Foreground(lipgloss.BrightBlack).Bold(true)
	stSel    = lipgloss.NewStyle().Bold(true)
	stRule   = lipgloss.NewStyle().Foreground(lipgloss.BrightBlack)
)

// commits renders "1 commit" or "n commits".
func commits(n int) string {
	if n == 1 {
		return "1 commit"
	}
	return fmt.Sprintf("%d commits", n)
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// pad pads or truncates s (which may contain ANSI codes) to exactly w cells.
func pad(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	if n := lipgloss.Width(s); n < w {
		s += strings.Repeat(" ", w-n)
	}
	return s
}

// health is the one-glyph summary in front of each host.
// inSync is true when nothing is left to do on a host: its target bookmark is
// main and pushed, and its checkout is clean and has nothing beyond main.
func (m *model) inSync(host string) bool {
	ref := m.repo.Hosts[host]
	p, probed := m.probes[host]
	return ref != nil && ref.HasMark && len(ref.Missing) == 0 && ref.Ahead == 0 && ref.Target.Pushed() &&
		probed && p.Done && p.Err == "" && p.HasRepo && !p.Dirty && !p.Conflict &&
		(p.Parent == ref.Target.Local.ID || p.Parent == m.repo.Main.Local.ID) && p.Rel.Ahead == 0
}

// health is the one-glyph summary in front of each host. Green exactly when
// the info pane shows the sleeping cat.
func (m *model) health(host string) string {
	ref := m.repo.Hosts[host]
	p, probed := m.probes[host]
	switch {
	case m.cfg.host(host).Disabled:
		return stDim.Render("○")
	case probed && p.Err != "", probed && p.Conflict, ref.Ahead > 0:
		return stRed.Render("●")
	case m.inSync(host):
		return stGreen.Render("●")
	case !probed || !p.Done:
		return stDim.Render("●")
	}
	return stYellow.Render("●")
}

func (m *model) targetCell(ref *HostRef) string {
	var s string
	switch {
	case !ref.HasMark && ref.Target.Origin != "":
		return stYellow.Render("untracked")
	case !ref.HasMark:
		return stYellow.Render("no bookmark")
	case ref.Ahead > 0:
		s = stRed.Render(fmt.Sprintf("+%d diverged", ref.Ahead))
	case len(ref.Missing) == 0:
		s = stGreen.Render("✓ main")
	default:
		s = stYellow.Render(fmt.Sprintf("−%d", len(ref.Missing))) + stDim.Render(" "+short(ref.Target.Local.ID))
	}
	switch {
	case ref.Target.Origin == "":
		s += stYellow.Render(" ⇡new")
	case !ref.Target.Pushed():
		s += stYellow.Render(" ⇡")
	}
	return s
}

func (m *model) checkoutCell(host string, ref *HostRef) string {
	p, ok := m.probes[host]
	switch {
	case m.probing[host] && (!ok || !p.Done):
		return m.spin.View()
	case !ok:
		return stDim.Render("—")
	case p.Err != "":
		if m.cfg.host(host).Disabled {
			return stDim.Render("disabled")
		}
		return stRed.Render("unreachable")
	case !p.HasRepo:
		return stRed.Render("no repo")
	case p.Parent == m.repo.Main.Local.ID:
		return stGreen.Render("main")
	case p.Parent == ref.Target.Local.ID:
		return "target"
	case !p.Rel.Known:
		return stMag.Render("unknown " + short(p.Parent))
	case p.Rel.Ahead > 0 && p.Rel.Behind == 0:
		return stCyan.Render(fmt.Sprintf("+%d new", p.Rel.Ahead)) + stDim.Render(" "+short(p.Parent))
	case p.Rel.Ahead > 0:
		return stMag.Render(fmt.Sprintf("+%d/−%d", p.Rel.Ahead, p.Rel.Behind)) + stDim.Render(" "+short(p.Parent))
	case p.Rel.Behind > 0:
		return stYellow.Render(fmt.Sprintf("−%d", p.Rel.Behind)) + stDim.Render(" "+short(p.Parent))
	}
	return stMag.Render("≠ main " + short(p.Parent))
}

func (m *model) jobCell(host string) string {
	j, ok := m.jobs[m.lastJob[host]]
	switch {
	case !ok:
		return ""
	case j.Running:
		return m.spin.View() + " " + stYellow.Render(j.Action.Name)
	case j.Err != nil:
		return stRed.Render("✗ " + j.Action.Name)
	}
	return stGreen.Render("✓ "+j.Action.Name) + stDim.Render(" "+ago(j.End))
}

type column struct {
	title string
	width int
}

func (m *model) columns() []column {
	hw := 6
	for _, h := range m.hosts {
		hw = max(hw, len(h)+2)
	}
	return []column{
		{"", 4}, {"HOST", hw}, {"TARGET", 16}, {"CHECKOUT", 16}, {"WC", 7},
		{"GEN", 5}, {"SWITCHED", 10}, {"JOB", 0},
	}
}

func (m *model) row(cols []column, cells []string) string {
	var b strings.Builder
	used := 0
	for i, c := range cols {
		w := c.width
		if w == 0 {
			w = max(m.width-used, 0)
		}
		b.WriteString(pad(cells[i], w))
		used += w
	}
	return strings.TrimRight(b.String(), " ")
}

func (m *model) tableView() []string {
	cols := m.columns()
	titles := make([]string, len(cols))
	for i, c := range cols {
		titles[i] = stHead.Render(c.title)
	}
	lines := []string{m.row(cols, titles)}
	for i, h := range m.hosts {
		ref := m.repo.Hosts[h]
		p, probed := m.probes[h]
		cur := " "
		if i == m.cursor {
			cur = stBlue.Render("▸")
		}
		mark := " "
		if m.marked[h] {
			mark = stCyan.Render("✚")
		}
		name := h
		if i == m.cursor {
			name = stSel.Render(h)
		}
		if h == m.local {
			name += stDim.Render(" ⌂")
		}
		wc, gen, sw := stDim.Render("—"), stDim.Render("—"), stDim.Render("—")
		if probed && p.Err == "" {
			if p.HasRepo {
				switch {
				case p.Conflict:
					wc = stRed.Render("conflict")
				case p.Dirty:
					wc = stYellow.Render("dirty")
				default:
					wc = stDim.Render("clean")
				}
			}
			if p.Gen > 0 {
				gen = fmt.Sprint(p.Gen)
			}
			sw = ago(p.Switched)
		}
		cells := []string{cur + mark + m.health(h), name, m.targetCell(ref), m.checkoutCell(h, ref), wc, gen, sw, m.jobCell(h)}
		lines = append(lines, m.row(cols, cells))
	}
	return lines
}

func (m *model) headerView() string {
	title := stTitle.Render("schaefer")
	if m.repo == nil {
		if m.repoErr != nil {
			return title + " " + stRed.Render(m.repoErr.Error())
		}
		return title + " " + m.spin.View() + stDim.Render(" reading "+m.repoDir)
	}
	r := m.repo
	parts := []string{stDim.Render(strings.Replace(m.repoDir, expandHome("~"), "~", 1))}
	main := "main " + stBold.Render(short(r.Main.Local.ID))
	if r.Main.Pushed() {
		main += stGreen.Render(" =origin")
	} else {
		main += stYellow.Render(" ≠origin " + short(r.Main.Origin))
	}
	parts = append(parts, main)
	switch {
	case r.Conflict:
		parts = append(parts, stRed.Render("@ conflict"))
	case r.Dirty:
		parts = append(parts, stYellow.Render("@ dirty"))
	default:
		parts = append(parts, stDim.Render("@ clean"))
	}
	if r.Heads > 1 {
		parts = append(parts, stYellow.Render(fmt.Sprintf("%d heads", r.Heads)))
	}
	if m.repoErr != nil {
		parts = append(parts, stRed.Render(m.repoErr.Error()))
	} else if m.repoLoading {
		parts = append(parts, m.spin.View())
	}
	return title + " " + strings.Join(parts, stDim.Render(" · "))
}

func (m *model) infoLines(host string) []string {
	ref := m.repo.Hosts[host]
	t := m.target(host)
	var l []string
	where := "local"
	if !t.Local {
		where = "ssh " + t.SSH
	}
	l = append(l, stBold.Render(host)+stDim.Render("  "+where+" · "+t.Repo))

	if ref.HasMark {
		tb := ref.Target
		push := stGreen.Render("pushed")
		if tb.Origin == "" {
			push = stYellow.Render("not on origin")
		} else if !tb.Pushed() {
			push = stYellow.Render("origin at " + short(tb.Origin))
		}
		l = append(l, fmt.Sprintf("%s %s %s  %s  %s",
			stDim.Render("target  "), stBlue.Render(short(tb.Local.ID)), tb.Local.Desc,
			stDim.Render(ago(tb.Local.Time)), push))
	} else if ref.Target.Origin != "" {
		l = append(l, stDim.Render("target  ")+" "+stYellow.Render("target-"+host+" only on origin, not tracked here"))
	} else {
		l = append(l, stDim.Render("target  ")+" "+stYellow.Render("no bookmark target-"+host+" yet"))
	}

	p, probed := m.probes[host]
	switch {
	case !probed || !p.Done:
		l = append(l, stDim.Render("host     not probed yet"))
	case p.Err != "":
		l = append(l, stDim.Render("host     ")+stRed.Render(p.Err))
	default:
		co := "no repository"
		if p.HasRepo {
			co = stBlue.Render(short(p.Parent))
			switch {
			case p.Parent == m.repo.Main.Local.ID:
				co += " = main"
			case p.Parent == ref.Target.Local.ID:
				co += " = target"
			case !p.Rel.Known:
				co += stMag.Render(" unknown here: commits on the host not pushed or not fetched")
			case p.Rel.Ahead > 0 && p.Rel.Behind == 0:
				co += fmt.Sprintf(" %d new on top of main", p.Rel.Ahead)
			case p.Rel.Ahead > 0:
				co += fmt.Sprintf(" side branch: %d ahead of main, %d behind", p.Rel.Ahead, p.Rel.Behind)
			default:
				co += fmt.Sprintf(" %d behind main", p.Rel.Behind)
			}
		}
		l = append(l, stDim.Render("checkout ")+co)
		l = append(l, stDim.Render("home     ")+fmt.Sprintf("generation %d, switched %s (%s)",
			p.Gen, ago(p.Switched), p.Switched.Format("2006-01-02 15:04"))+stDim.Render("  probed "+ago(p.At)))
	}

	for _, h := range m.hints(host, ref, p, probed) {
		l = append(l, m.wrapHint(h)...)
	}

	if m.inSync(host) {
		l = append(l, "")
		for _, a := range sleepingCat {
			l = append(l, "  "+stGreen.Render(a))
		}
		l = append(l, "", stDim.Render(fmt.Sprintf("  %s is up to date with main · %s · switched %s",
			host, short(m.repo.Main.Local.ID), ago(p.Switched))))
	}

	// Two lists that must not be confused: work on the host that main lacks
	// (cyan, +), and main's commits the host lacks (yellow, −).
	if probed && p.Err == "" && len(p.Rel.New) > 0 {
		l = append(l, "", stCyan.Bold(true).Render(fmt.Sprintf("▲ %s on %s, not in main yet", commits(len(p.Rel.New)), host))+
			stDim.Render("  main..checkout · to roll out: b, s, P or d"))
		l = append(l, commitLines(p.Rel.New, stCyan.Render("┃ +"))...)
	}
	if len(ref.Missing) > 0 {
		l = append(l, "", stYellow.Bold(true).Render(fmt.Sprintf("▼ %s on main, not deployed to %s yet", commits(len(ref.Missing)), host))+
			stDim.Render("  target..main · to deploy: d"))
		l = append(l, commitLines(ref.Missing, stYellow.Render("┃ −"))...)
	}
	return l
}

// hints explain in plain words what is off with a host and which key fixes it.
func (m *model) hints(host string, ref *HostRef, p Probe, probed bool) []string {
	var hints []string
	bm := targetPrefix + host
	switch {
	case !ref.HasMark && ref.Target.Origin != "":
		hints = append(hints, "The bookmark "+bm+" exists on origin but is not tracked in the repository "+
			"here, so it has no local copy (as after a fresh clone). Track it with: jj bookmark track "+
			bm+"@origin")
	case !ref.HasMark:
		hints = append(hints, "There is no bookmark "+bm+" yet. Create it once with: jj bookmark create "+
			bm+" -r main, then push it (P). bookmarks-sync only moves existing bookmarks.")
	}
	if ref.HasMark && probed && p.Err == "" && p.HasRepo && p.Parent != ref.Target.Local.ID {
		// Both behind counts are relative to main, so on a linear history the
		// smaller one is the newer commit.
		switch {
		case !p.Rel.Known:
			hints = append(hints, "The repository on "+host+" has a commit checked out that is unknown here. "+
				"It was probably committed on "+host+" and not pushed yet: push (P) it from there. "+
				"If another machine pushed it, fetch (f) here.")
		case p.Rel.Ahead > 0 && p.Rel.Behind == 0:
			hints = append(hints, fmt.Sprintf("The repository on %s is ahead of main by %s (listed "+
				"below in cyan). To roll that out: bookmarks-sync (b) moves main and the target bookmark "+
				"there, then switch (s) and push (P). Deploy (d) does all of that.",
				host, commits(p.Rel.Ahead)))
		case p.Rel.Ahead > 0:
			hints = append(hints, fmt.Sprintf("The repository on %s has a side branch checked out: %s "+
				"that main lacks, and %d on main that it lacks. Rebase it onto main, e.g. in "+
				"jjui (J) or a shell (o).", host, commits(p.Rel.Ahead), p.Rel.Behind))
		case p.Rel.Behind < len(ref.Missing):
			hints = append(hints, fmt.Sprintf("The repository on %s has %s checked out that are newer than its "+
				"target bookmark says are deployed. Either they were switched to but the bookmark was never "+
				"moved (bookmarks-sync, b), or they were pulled but not switched to yet (switch, s). "+
				"Deploy (d) covers both cases.", host, commits(len(ref.Missing)-p.Rel.Behind)))
		case p.Rel.Behind > len(ref.Missing):
			hints = append(hints, "The repository on "+host+" has an older commit checked out than its target "+
				"bookmark, so the next switch there would go back in time. Pull (p) first, or deploy (d).")
		default:
			hints = append(hints, "The repository on "+host+" has a different commit checked out than its "+
				"target bookmark. Look at it with jjui (J) or a shell (o).")
		}
	}
	if ref.Ahead > 0 {
		hints = append(hints, fmt.Sprintf("The target bookmark has %s that main does not have: they "+
			"were deployed to %s but never made it into main. Rebase them onto main (or merge), then push.",
			commits(ref.Ahead), host))
	}
	if ref.HasMark && !ref.Target.Pushed() {
		hints = append(hints, "The target bookmark points somewhere else here than on origin. "+
			"If it was moved on this machine, push (P); if another machine moved it, fetch (f).")
	}
	if len(ref.Missing) > 0 {
		hints = append(hints, fmt.Sprintf("%s on main not deployed to %s yet. Deploy (d) runs "+
			"pull → bookmarks-sync → switch → push there.", commits(len(ref.Missing)), host))
	}
	return hints
}

// wrapHint renders a hint as an arrow and a paragraph wrapped to the pane.
func (m *model) wrapHint(h string) []string {
	text := lipgloss.NewStyle().Width(max(m.width-4, 20)).Render(h)
	lines := strings.Split(text, "\n")
	for i := range lines {
		lead := "  "
		if i == 0 {
			lead = stYellow.Render("→ ")
		}
		lines[i] = lead + strings.TrimRight(lines[i], " ")
	}
	return lines
}

// sleepingCat is shown when a host has nothing left to do.
// ASCII art by Felix Lee.
var sleepingCat = []string{
	"  |\\      _,,,---,,_",
	"  /,`.-'`'    -.  ;-;;,_",
	" |,4-  ) )-,_..;\\ (  `'-'",
	"'---''(_/--'  `-'\\_)     all in sync",
}

func commitLines(cs []Commit, gutter string) []string {
	var l []string
	for _, c := range cs {
		l = append(l, fmt.Sprintf("  %s %s %s %s %s", gutter, stBlue.Render(short(c.ID)), stMag.Render(c.Change),
			stDim.Render(pad(ago(c.Time), 9)), c.Desc))
	}
	return l
}

func (m *model) logLines(host string) []string {
	j, ok := m.jobs[m.lastJob[host]]
	if !ok {
		return []string{stDim.Render("no job has run on " + host + " yet")}
	}
	return j.Lines
}

func (m *model) chromeHeight() int {
	h := 2 + 1 + len(m.hosts) + 1 + 1 // header, blank, table, blank, pane rule
	h += 1                            // status line
	h += lipgloss.Height(m.help.View(m.keys))
	return h
}

// syncPane refreshes the bottom pane; reset scrolls it to the natural place
// (top for info, bottom for logs). Logs follow new output while at the bottom.
func (m *model) syncPane(reset bool) {
	m.vp.SetWidth(m.width)
	m.vp.SetHeight(max(m.height-m.chromeHeight(), 3))
	host := m.selected()
	if m.repo == nil || host == "" {
		m.vp.SetContentLines(nil)
		return
	}
	if m.pane == paneInfo {
		m.vp.SetContentLines(m.infoLines(host))
		if reset {
			m.vp.GotoTop()
		}
		return
	}
	follow := reset || m.vp.AtBottom()
	m.vp.SetContentLines(m.logLines(host))
	if follow {
		m.vp.GotoBottom()
	}
}

func (m *model) paneRule() string {
	host := m.selected()
	tabs := []string{"info", "log"}
	for i, t := range tabs {
		if pane(i) == m.pane {
			tabs[i] = stBold.Render("[" + t + "]")
		} else {
			tabs[i] = stDim.Render(" " + t + " ")
		}
	}
	label := " " + host + " " + strings.Join(tabs, "") + " "
	if m.pane == paneLog && m.vp.TotalLineCount() > m.vp.Height() {
		label += stDim.Render(fmt.Sprintf("%d%% ", int(m.vp.ScrollPercent()*100)))
	}
	rest := max(m.width-lipgloss.Width(label)-2, 0)
	return stRule.Render("──") + label + stRule.Render(strings.Repeat("─", rest))
}

func (m *model) View() tea.View {
	var b strings.Builder
	b.WriteString(m.headerView() + "\n\n")
	if m.repo != nil {
		for _, l := range m.tableView() {
			b.WriteString(l + "\n")
		}
		b.WriteString("\n" + m.paneRule() + "\n")
		b.WriteString(m.vp.View() + "\n")
	}
	switch {
	case m.confirm != nil:
		b.WriteString(stYellow.Render(fmt.Sprintf("Run %s on %s? ", m.confirm.action.title(), strings.Join(m.confirm.hosts, ", "))) +
			stKey.Render("y") + stDim.Render("/") + stKey.Render("N"))
	case m.statusErr:
		b.WriteString(stRed.Render(m.status))
	default:
		b.WriteString(stDim.Render(m.status))
	}
	b.WriteString("\n" + m.help.View(m.keys))

	v := tea.NewView(b.String())
	v.AltScreen = true
	v.WindowTitle = "schaefer"
	return v
}
