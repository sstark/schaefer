package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A non-login ssh session does not always have nix in PATH (macOS), so every
// script starts by adding the usual profile directories.
const prelude = `export PATH="$HOME/.nix-profile/bin:/etc/profiles/per-user/$USER/bin:/nix/var/nix/profiles/default/bin:/run/current-system/sw/bin:$PATH"
`

const probeScript = `p="$HOME/.local/state/nix/profiles/home-manager"
echo "gen=$(readlink "$p")"
echo "mtime=$(stat -c %Y "$p" 2>/dev/null || stat -f %m "$p" 2>/dev/null)"
if cd "$R" 2>/dev/null; then
  echo "repo=yes"
  wc() { jj log --no-pager --color=never --no-graph -r @ -T 'if(empty,"clean","dirty") ++ " " ++ if(conflict,"conflict","-") ++ " " ++ parents.map(|c| c.commit_id().short(12)).join(",")'; }
  # warnings on stderr (deprecated config, ...) must not hide the answer
  if out=$(wc 2>/dev/null); then
    echo "wc=$out"
  else
    echo "wc=$(wc 2>&1 | grep -m1 '^Error' || echo 'jj log failed')"
  fi
else
  echo "repo=no"
fi
`

// Probe is the state of a host, read over ssh (or locally for this host).
type Probe struct {
	Done     bool
	Err      string
	Gen      int       // home-manager generation
	Switched time.Time // when that generation was made current
	HasRepo  bool
	Dirty    bool
	Conflict bool
	Parent   string   // commit id of @- in the host's checkout
	Rel      Relation // where Parent stands in the local repository
	At       time.Time
}

var genRe = regexp.MustCompile(`home-manager-(\d+)-link`)

// Target says where and how to run things for one host.
type Target struct {
	Name    string
	Local   bool
	SSH     string
	Repo    string // shell expression for the repository path
	Timeout int
	Agent   bool   // forward the ssh agent
	Mark    string // the host's target bookmark, passed to its jobs
}

func newTarget(cfg Config, name, local string) Target {
	hc := cfg.host(name)
	t := Target{Name: name, Local: name == local, SSH: hc.SSH, Timeout: cfg.ConnectTimeout, Agent: cfg.ForwardAgent,
		Mark: cfg.TargetPrefix + name}
	switch {
	case t.Local:
		t.Repo = cfg.Repo
	case hc.Repo != "":
		t.Repo = hc.Repo
	default:
		t.Repo = homeRelative(cfg.Repo)
	}
	if t.Repo == "~" || strings.HasPrefix(t.Repo, "~/") {
		t.Repo = "$HOME" + strings.TrimPrefix(t.Repo, "~")
	}
	return t
}

// script prefixes body with the PATH setup, R (the repository) and
// SCHAEFER_TARGET (the host's target bookmark, for the Taskfile).
// homeRelative turns a path under the local home back into ~/…, so that on
// another host it means the same place in that host's home.
func homeRelative(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == "/" {
		return p
	}
	if p == home {
		return "~"
	}
	if rel, ok := strings.CutPrefix(p, home+"/"); ok {
		return "~/" + rel
	}
	return p
}

func (t Target) script(body string) string {
	return prelude + fmt.Sprintf("R=\"%s\"\nexport SCHAEFER_TARGET=\"%s\"\n", t.Repo, t.Mark) + body
}

// command returns a command that reads a POSIX shell script on stdin and runs
// it on the target. Jobs get the agent, probes do not need it.
func (t Target) command(ctx context.Context, agent bool) *exec.Cmd {
	if t.Local {
		return exec.CommandContext(ctx, "sh", "-s")
	}
	args := []string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=" + strconv.Itoa(t.Timeout)}
	if agent && t.Agent {
		args = append(args, "-A")
	}
	return exec.CommandContext(ctx, "ssh", append(args, t.SSH, "sh", "-s")...)
}

// interactive returns a command with a terminal, for exec'ing from the TUI.
// The script must not contain single quotes: on the remote side it passes
// through the login shell, and fish treats \' inside quotes differently.
func (t Target) interactive(script string) *exec.Cmd {
	full := t.script(script)
	if t.Local {
		return exec.Command("sh", "-c", full)
	}
	if strings.Contains(full, "'") {
		panic("interactive script contains a single quote")
	}
	args := []string{"-t"}
	if t.Agent {
		args = append(args, "-A")
	}
	return exec.Command("ssh", append(args, t.SSH, "sh -c '"+full+"'")...)
}

func probe(t Target, localRepo string) Probe {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(t.Timeout+15)*time.Second)
	defer cancel()
	cmd := t.command(ctx, false)
	cmd.Stdin = strings.NewReader(t.script(probeScript))
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	p := Probe{Done: true, At: time.Now()}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if ctx.Err() != nil {
			msg = "timed out"
		}
		if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
			msg = msg[i+1:]
		}
		if msg == "" {
			msg = err.Error()
		}
		p.Err = msg
		return p
	}
	for line := range strings.Lines(string(out)) {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch k {
		case "gen":
			if m := genRe.FindStringSubmatch(v); m != nil {
				p.Gen, _ = strconv.Atoi(m[1])
			}
		case "mtime":
			if sec, err := strconv.ParseInt(v, 10, 64); err == nil {
				p.Switched = time.Unix(sec, 0)
			}
		case "repo":
			p.HasRepo = v == "yes"
		case "wc":
			f := strings.Fields(v)
			if len(f) == 3 && (f[0] == "clean" || f[0] == "dirty") {
				p.Dirty = f[0] == "dirty"
				p.Conflict = f[1] == "conflict"
				p.Parent, _, _ = strings.Cut(f[2], ",")
			} else {
				p.Err = "jj: " + v
			}
		}
	}
	p.Rel = relate(localRepo, p.Parent)
	return p
}

// ansiNoise matches escape sequences other than colours (SGR), which would
// garble the log pane: cursor movement, erasing, OSC titles and links.
var ansiNoise = regexp.MustCompile(`\x1b\[[0-9;?]*[A-La-ln-z]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[()][0-9A-Za-z]`)

func cleanLine(s string) string {
	s = strings.TrimRight(s, "\r")
	// progress output redraws a line with \r: keep what was drawn last
	if i := strings.LastIndexByte(s, '\r'); i >= 0 {
		s = s[i+1:]
	}
	s = ansiNoise.ReplaceAllString(s, "")
	return strings.ReplaceAll(s, "\t", "    ")
}

type jobLineMsg struct {
	id   int
	line string
}

type jobDoneMsg struct {
	id  int
	err error
}

// runJob runs script on t, sending its output line by line to events.
func runJob(ctx context.Context, id int, t Target, script string, events chan<- any) {
	cmd := t.command(ctx, true)
	cmd.Stdin = strings.NewReader(t.script(script))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(os.Environ(), "TERM=dumb")
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		events <- jobDoneMsg{id, err}
		return
	}
	read := make(chan struct{})
	go func() {
		defer close(read)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			events <- jobLineMsg{id, cleanLine(sc.Text())}
		}
		io.Copy(io.Discard, pr)
	}()
	err := cmd.Wait()
	pw.Close()
	<-read // all output before the done message
	if ctx.Err() != nil {
		err = fmt.Errorf("cancelled")
	}
	events <- jobDoneMsg{id, err}
}
