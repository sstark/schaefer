// schaefer keeps your home-manager herd in sync, with jj and Task: it shows
// where each host's target bookmark stands relative to main, what each host
// has checked out and switched to, and runs the Taskfile tasks (pull,
// bookmarks-sync, switch, push, ...) locally or over ssh.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
)

func main() {
	cfgFile := flag.String("config", configPath(), "config file (optional)")
	repo := flag.String("repo", "", "home-manager repository (default from config, else ~/git/hm)")
	flag.Parse()

	cfg, err := loadConfig(*cfgFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "schaefer:", err)
		os.Exit(1)
	}
	if *repo != "" {
		cfg.Repo = expandHome(*repo)
	}
	if _, err := os.Stat(cfg.Repo); err != nil {
		fmt.Fprintln(os.Stderr, "schaefer:", err)
		os.Exit(1)
	}

	if _, err := tea.NewProgram(newModel(cfg)).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "schaefer:", err)
		os.Exit(1)
	}
}
