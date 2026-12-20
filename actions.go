package main

import (
	"fmt"
	"strings"
)

// Action is a sequence of Taskfile tasks run in the repository on a host.
type Action struct {
	Name    string
	Steps   []string
	Confirm bool // ask before running
	Pushes  bool // changes origin: fetch locally afterwards
}

var (
	actFetch  = Action{Name: "fetch", Steps: []string{"fetch"}}
	actPull   = Action{Name: "pull", Steps: []string{"pull"}}
	actSync   = Action{Name: "bookmarks-sync", Steps: []string{"bookmarks-sync"}, Confirm: true}
	actSwitch = Action{Name: "switch", Steps: []string{"switch"}, Confirm: true}
	actPush   = Action{Name: "push", Steps: []string{"push"}, Pushes: true}
	// The whole round on a host: bring the checkout to main, move the target
	// bookmark just before the switch (see CLAUDE.md), switch, publish.
	actDeploy = Action{
		Name:    "deploy",
		Steps:   []string{"pull", "bookmarks-sync", "switch", "push"},
		Confirm: true,
		Pushes:  true,
	}
)

func (a Action) script() string {
	var b strings.Builder
	b.WriteString("set -e\nexec 2>&1\ncd \"$R\"\n")
	for i, s := range a.Steps {
		fmt.Fprintf(&b, "printf '\\n▸ [%d/%d] task %s\\n'\ntask %s\n", i+1, len(a.Steps), s, s)
	}
	return b.String()
}

func (a Action) title() string {
	if len(a.Steps) > 1 {
		return a.Name + " (" + strings.Join(a.Steps, " → ") + ")"
	}
	return a.Name
}
