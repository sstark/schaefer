# schaefer

A TUI that keeps the herd together: every host of a home-manager flake
repository (managed with jj, a Taskfile and `target-<host>` bookmarks) at a
glance, and the Taskfile tasks one key away, locally or over ssh.

```
 schaefer  ~/git/hm · main 9af98c49 =origin · @ clean

    HOST           TARGET          CHECKOUT        WC     GEN  SWITCHED  JOB
▸ ● desktop ⌂      −5 83bff1b1     main            clean  866  7h ago
  ● laptop         −12 87817ae4    target          clean  50   13h ago
  ● server         −5 83bff1b1     target          clean  216  7h ago    ✓ fetch just now
  ● buildbox       ✓ main          main            clean  5    2h ago
```

## Columns

| Column   | Meaning |
| -------- | ------- |
| ●        | green: on main and settled; yellow: something to do; red: unreachable, conflict or diverged |
| HOST     | from the `target-<host>` bookmarks and `hosts/<host>.nix`; ⌂ marks this machine |
| TARGET   | `target-<host>` relative to main: `✓ main` or `−N` commits behind; `⇡` = not pushed |
| CHECKOUT | what `@-` is in the host's own repository: `main`, `target`, `−N` behind main, or `unknown` (commits that never reached origin) |
| WC       | the host's working copy: clean, dirty, conflict |
| GEN      | current home-manager generation on the host |
| SWITCHED | when that generation became current |
| JOB      | the last action run from here on that host |

The bottom pane (`tab`) shows either details for the selected host (the
commits it does not have yet, hints on what to do) or the live output of
its last job.

## Keys

| Key       | Action |
| --------- | ------ |
| `d`       | deploy: `task pull` → `bookmarks-sync` → `switch` → `push` |
| `p` `b` `s` `P` `f` | `task pull` / `bookmarks-sync` / `switch` / `push` / `fetch` |
| `space`   | mark a host; actions run on all marked hosts in parallel |
| `a`       | mark all hosts that are behind main |
| `c`       | `task commit` on the host (opens the editor) |
| `o`       | shell in the repository on the host |
| `J`       | jjui on the host |
| `x`       | cancel the selected host's job |
| `tab`     | toggle info / log pane, `pgup`/`pgdn` scroll it |
| `r`       | refresh: reread the local repository, probe all hosts |
| `?`       | all keys |

Actions that move bookmarks or switch ask first, as does anything run on
several hosts. After a host pushed, schaefer fetches locally so the table
shows the new state.

## How it works

- The local state comes from `jj` in the local repository (read-only, apart
  from snapshotting the working copy).
- Each host is probed with one `ssh host sh -s` (locally without ssh) that
  reads the home-manager profile link and the repository's `@`.
- Jobs run `task …` in the host's repository, through `ssh -T -A` so git
  on the host can reach origin with the local agent.

## Configuration

Optional, in `~/.config/schaefer/config.toml`; see
[`config.example.toml`](config.example.toml). Hosts that cannot be reached
from here (work machines) can be `disabled`.

## Build

```sh
go build          # or
nix build         # or nix run
```
