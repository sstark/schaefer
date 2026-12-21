package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Commit is a commit as seen in the local repository.
type Commit struct {
	ID     string // commit id, 12 chars
	Change string // change id, 8 chars
	Time   time.Time
	Desc   string // first line of the description
}

// Bookmark is a bookmark's local target and its target on origin.
type Bookmark struct {
	Local  Commit
	Origin string // commit id on origin, "" if absent
}

func (b Bookmark) Pushed() bool { return b.Local.ID == b.Origin }

// HostRef is what the local repository knows about a host.
type HostRef struct {
	Mark    string // name of the host's target bookmark: <prefix><host>
	Target  Bookmark
	HasMark bool     // a local target bookmark exists
	Missing []Commit // target..main: commits the host has not got yet
	Ahead   int      // main..target: commits on target that main lacks
}

// RepoState is the state of the local repository.
type RepoState struct {
	Main     Bookmark
	Hosts    map[string]*HostRef
	Dirty    bool
	Conflict bool
	Parents  []string // commit ids of @-
	Heads    int      // non-empty visible heads
	Loaded   time.Time
}

func jj(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "jj", append([]string{"--no-pager", "--color=never"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("jj %s: %s", args[0], strings.TrimSpace(string(ee.Stderr)))
		}
		return "", err
	}
	return string(out), nil
}

const commitTemplate = `commit_id.short(12) ++ "\t" ++ change_id.short(8) ++ "\t" ++ committer.timestamp().format("%s") ++ "\t" ++ description.first_line() ++ "\n"`

func parseCommits(out string) []Commit {
	var cs []Commit
	for line := range strings.Lines(out) {
		f := strings.SplitN(strings.TrimRight(line, "\n"), "\t", 4)
		if len(f) < 4 {
			continue
		}
		sec, _ := strconv.ParseInt(f[2], 10, 64)
		cs = append(cs, Commit{ID: f[0], Change: f[1], Time: time.Unix(sec, 0), Desc: f[3]})
	}
	return cs
}

// hostFiles lists the host names that files matching pattern (see
// Config.HostFiles) give in the repository, as hosts that may not have a
// target bookmark yet.
func hostFiles(dir, pattern string) []string {
	before, after, ok := strings.Cut(pattern, "*")
	if !ok {
		return nil
	}
	matches, _ := filepath.Glob(filepath.Join(dir, filepath.FromSlash(pattern)))
	var hosts []string
	for _, m := range matches {
		rel, err := filepath.Rel(dir, m)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		if name, ok := strings.CutPrefix(rel, before); ok {
			if name, ok := strings.CutSuffix(name, after); ok && hostNameRe.MatchString(name) {
				hosts = append(hosts, name)
			}
		}
	}
	return hosts
}

// loadRepo reads the local repository. Hosts are those with a target
// bookmark, those that host files name and those in the config, less the
// ignored ones.
func loadRepo(dir string, cfg Config) (*RepoState, error) {
	prefix := cfg.TargetPrefix
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st := &RepoState{Hosts: map[string]*HostRef{}, Loaded: time.Now()}

	// The only call that snapshots the working copy; all others skip that.
	out, err := jj(ctx, dir, "log", "--no-graph", "-r", "@", "-T",
		`if(empty, "clean", "dirty") ++ "\t" ++ if(conflict, "conflict", "-") ++ "\t" ++ parents.map(|c| c.commit_id().short(12)).join(",") ++ "\n"`)
	if err != nil {
		return nil, err
	}
	f := strings.Split(strings.TrimSpace(out), "\t")
	if len(f) == 3 {
		st.Dirty = f[0] == "dirty"
		st.Conflict = f[1] == "conflict"
		st.Parents = strings.Split(f[2], ",")
	}

	ro := []string{"--ignore-working-copy"}
	out, err = jj(ctx, dir, append(ro, "bookmark", "list", "--all-remotes", "-T",
		`name ++ "\t" ++ if(remote, remote, ".") ++ "\t" ++ if(normal_target, normal_target.commit_id().short(12) ++ "\t" ++ normal_target.change_id().short(8) ++ "\t" ++ normal_target.committer().timestamp().format("%s") ++ "\t" ++ normal_target.description().first_line(), "?\t\t0\t(conflicted bookmark)") ++ "\n"`)...)
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(out) {
		f := strings.SplitN(strings.TrimRight(line, "\n"), "\t", 6)
		if len(f) < 6 {
			continue
		}
		name, remote := f[0], f[1]
		var b *Bookmark
		switch {
		case name == "main":
			b = &st.Main
		case strings.HasPrefix(name, prefix) && name != prefix:
			host := strings.TrimPrefix(name, prefix)
			if st.Hosts[host] == nil {
				st.Hosts[host] = &HostRef{Mark: name}
			}
			// Only a local bookmark can be used in revsets: one that is
			// only on origin (untracked, as after a fresh clone) is not.
			if remote == "." {
				st.Hosts[host].HasMark = true
			}
			b = &st.Hosts[host].Target
		default:
			continue
		}
		switch remote {
		case ".":
			sec, _ := strconv.ParseInt(f[4], 10, 64)
			b.Local = Commit{ID: f[2], Change: f[3], Time: time.Unix(sec, 0), Desc: f[5]}
		case "origin":
			b.Origin = f[2]
		}
	}

	more := hostFiles(dir, cfg.HostFiles)
	for h := range cfg.Hosts {
		if hostNameRe.MatchString(h) {
			more = append(more, h)
		}
	}
	for _, h := range more {
		if st.Hosts[h] == nil {
			st.Hosts[h] = &HostRef{Mark: prefix + h}
		}
	}
	for h := range st.Hosts {
		if cfg.ignored(h) {
			delete(st.Hosts, h)
		}
	}

	for _, ref := range st.Hosts {
		if !ref.HasMark {
			continue
		}
		bm := ref.Mark
		out, err := jj(ctx, dir, append(ro, "log", "--no-graph", "-r", bm+"..main", "-T", commitTemplate)...)
		if err != nil {
			return nil, err
		}
		ref.Missing = parseCommits(out)
		out, err = jj(ctx, dir, append(ro, "log", "--no-graph", "-r", "main.."+bm, "-T", `"x"`)...)
		if err != nil {
			return nil, err
		}
		ref.Ahead = len(out)
	}

	out, err = jj(ctx, dir, append(ro, "log", "--no-graph", "-r", "visible_heads() & ~empty()", "-T", `"x"`)...)
	if err != nil {
		return nil, err
	}
	st.Heads = len(out)
	return st, nil
}

// Relation says where a commit stands relative to main in the local repository.
type Relation struct {
	Known  bool // the local repository has the commit
	Behind int  // commits in id..main
	Ahead  int  // commits in main..id: new work not in main yet
	New    []Commit
}

func relate(dir, id string) Relation {
	if id == "" {
		return Relation{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ro := "--ignore-working-copy"
	out, err := jj(ctx, dir, ro, "log", "--no-graph", "-r", "present("+id+")", "-T", `"x"`)
	if err != nil || out == "" {
		return Relation{}
	}
	rel := Relation{Known: true}
	if out, err := jj(ctx, dir, ro, "log", "--no-graph", "-r", id+"..main", "-T", `"x"`); err == nil {
		rel.Behind = len(out)
	}
	if out, err := jj(ctx, dir, ro, "log", "--no-graph", "-r", "main.."+id, "-T", commitTemplate); err == nil {
		rel.New = parseCommits(out)
		rel.Ahead = len(rel.New)
	}
	return rel
}

// fetch runs jj git fetch in the local repository, for after a host pushed.
func fetch(dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, err := jj(ctx, dir, "git", "fetch")
	return err
}

// hostList returns all hosts, the local one first, then alphabetically.
func hostList(st *RepoState, local string) []string {
	var hosts []string
	for h := range st.Hosts {
		hosts = append(hosts, h)
	}
	sort.Slice(hosts, func(i, j int) bool {
		if (hosts[i] == local) != (hosts[j] == local) {
			return hosts[i] == local
		}
		return strings.ToLower(hosts[i]) < strings.ToLower(hosts[j])
	})
	return hosts
}

func shortHostname() string {
	h, _ := os.Hostname()
	h, _, _ = strings.Cut(h, ".")
	return h
}
