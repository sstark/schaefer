package main

import "charm.land/bubbles/v2/key"

type keyMap struct {
	Up, Down, Mark, MarkBehind, Escape          key.Binding
	Fetch, Pull, Sync, Switch, Push, Deploy     key.Binding
	Commit, Shell, JJUI, Cancel                 key.Binding
	Pane, PageUp, PageDown, Refresh, Help, Quit key.Binding
	Yes                                         key.Binding
}

func defaultKeys() keyMap {
	b := func(help, desc string, keys ...string) key.Binding {
		return key.NewBinding(key.WithKeys(keys...), key.WithHelp(help, desc))
	}
	return keyMap{
		Up:         b("↑/k", "up", "up", "k"),
		Down:       b("↓/j", "down", "down", "j"),
		Mark:       b("space", "mark", "space", " "),
		MarkBehind: b("a", "mark all behind", "a"),
		Escape:     b("esc", "clear marks", "esc"),
		Fetch:      b("f", "fetch", "f"),
		Pull:       b("p", "pull", "p"),
		Sync:       b("b", "bookmarks-sync", "b"),
		Switch:     b("s", "switch", "s"),
		Push:       b("P", "push", "P", "shift+p"),
		Deploy:     b("d", "deploy: pull→sync→switch→push", "d"),
		Commit:     b("c", "commit (editor)", "c"),
		Shell:      b("o", "shell in repo", "o"),
		JJUI:       b("J", "jjui", "J", "shift+j"),
		Cancel:     b("x", "cancel job", "x"),
		Pane:       b("tab", "info/log", "tab"),
		PageUp:     b("pgup", "scroll up", "pgup", "ctrl+u"),
		PageDown:   b("pgdn", "scroll down", "pgdown", "ctrl+d"),
		Refresh:    b("r", "refresh", "r"),
		Help:       b("?", "more keys", "?"),
		Quit:       b("q", "quit", "q", "ctrl+c"),
		Yes:        b("y", "yes", "y", "Y", "enter"),
	}
}

func (k keyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Deploy, k.Pull, k.Sync, k.Switch, k.Push, k.Fetch, k.Mark, k.Pane, k.Help, k.Quit}
}

func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Mark, k.MarkBehind, k.Escape},
		{k.Deploy, k.Pull, k.Sync, k.Switch, k.Push, k.Fetch},
		{k.Commit, k.Shell, k.JJUI, k.Cancel},
		{k.Pane, k.PageUp, k.PageDown, k.Refresh, k.Help, k.Quit},
	}
}
