<p align="center"><img src="logo.svg" width="200" alt="A shepherd with his crook and his dog on a hill under the full moon, watching over a moonlit flock"></p>

# schaefer

**Keep your home-manager herd in sync, with jj and Task.**

One home-manager flake, many machines, and each of them drifts in its own
way: one was switched last week, one pulled but never switched, one carries a
commit nobody pushed. schaefer shows the whole herd on one screen: how far
each host's `target-<host>` bookmark trails `main`, what the host really has
checked out, and when it last switched. Then it herds the stragglers home:
pull, bookmarks-sync, switch and push run as your own Taskfile tasks, on this
machine or over ssh, for one host or all marked hosts at once.

```
 schaefer  ~/git/hm · main 9af98c49 =origin · @ clean

    HOST           TARGET          CHECKOUT        WC     GEN  SWITCHED  JOB
▸ ● desktop ⌂      −5 83bff1b1     main            clean  866  7h ago
  ● laptop         −12 87817ae4    target          clean  50   13h ago
  ● server         −5 83bff1b1     target          clean  216  7h ago    ✓ fetch just now
  ● buildbox       ✓ main          main            clean  5    2h ago
```

## Assumptions

schaefer is built around one particular workflow and expects the repository
to follow it:

- **A checkout on every host.** Every host has its own checkout of the
  repository, at `~/git/hm` unless configured otherwise: `repo` in the
  config (or `-repo`) sets the path for all hosts, and
  `[hosts.<name>] repo = "…"` overrides it for one. A path under your home
  directory means the same place under each host's home, so `~/src/hm`
  works for a Linux and a macOS host alike.
- **jj.** The repository is a [jj](https://jj-vcs.github.io/jj/) repository
  (colocated with git is fine) with `main` as trunk and a git remote
  `origin` that all hosts push to and fetch from.
- **`target-<host>` bookmarks.** Every host has a bookmark `target-<host>`
  that marks the commit the host was last switched to. It lags behind
  `main` until the host is deployed. `<host>` is the short host name
  (`hostname -s`) and also the ssh destination unless configured otherwise.
  The prefix `target-` can be changed with `target_prefix` in the config.
  Hosts without a bookmark yet are picked up from files in the repository,
  `hosts/<host>.nix` by default (`host_files`, e.g. `machines/*/home.nix`,
  or `""` for none), and from `[hosts.<name>]` in the config.
  `ignore_hosts` (default `common`, `default`) names what is never a host.
- **A Taskfile does the work.** schaefer itself only reads state; every
  action runs a [Task](https://taskfile.dev) target in the repository on
  the host, so the Taskfile decides what actually happens. It needs these
  tasks:

  | Task             | Expected behaviour |
  | ---------------- | ------------------ |
  | `fetch`          | `jj git fetch` |
  | `pull`           | fetch, then `jj new` on the single non-empty head |
  | `bookmarks-sync` | move `main` and `target-<host>` (`$SCHAEFER_TARGET`) to the current commit, then `jj new` |
  | `switch`         | build and activate the home-manager generation, e.g. `nh home switch .` |
  | `push`           | `jj git push` the bookmarks |
  | `commit`         | `jj commit`, opening the editor |

  [`Taskfile.example.yml`](Taskfile.example.yml) implements all of them
  (and a few more for use by hand). Every job gets the host's target
  bookmark as `$SCHAEFER_TARGET`, so the Taskfile follows `target_prefix`;
  the example falls back to `target-<host>` when run by hand. For a new host, create its bookmark
  once with `jj bookmark create target-<host> -r main`, since
  `bookmarks-sync` only moves existing bookmarks.

- **Hosts.** `jj`, `task` and home-manager are installed through nix on
  every host (schaefer adds `~/.nix-profile/bin` and friends to `PATH`,
  since non-login ssh sessions often lack them), and they are reachable by
  ssh with key authentication. Git on the hosts reaches `origin` through
  the forwarded local ssh agent.

## Columns

| Column   | Meaning |
| -------- | ------- |
| ●        | green: on main and settled; yellow: something to do; red: unreachable, conflict or diverged |
| HOST     | from the `target-<host>` bookmarks, the host files (`hosts/<host>.nix`) and the config; ⌂ marks this machine |
| TARGET   | `target-<host>` relative to main: `✓ main` or `−N` commits behind; `⇡` = not pushed; `no bookmark` or `untracked` (only on origin, as after a fresh clone: `jj bookmark track target-<host>@origin`) |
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
| `space`   | mark a host; actions run on all marked hosts in parallel, and the marks stay until `esc` |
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

Optional, in `~/.config/schaefer/config.toml`;
[`config.example.toml`](config.example.toml) lists every setting with its
default, commented out. Hosts that cannot be reached
from here (work machines) can be `disabled`.

## Home Manager

The flake has a Home Manager module (`homeManagerModules.default`, also
available as `homeModules.default`):

```nix
# flake.nix
inputs.schaefer = {
  url = "github:sstark/schaefer";
  inputs.nixpkgs.follows = "nixpkgs";
};

# in your home configuration's modules
schaefer.homeManagerModules.default
{
  programs.schaefer = {
    enable = true;
    settings = {            # written to ~/.config/schaefer/config.toml
      repo = "~/src/hm";    # examples: the default is ~/git/hm
      hosts.workbox.disabled = true;
    };
  };
}
```

`settings` takes the same keys as
[`config.example.toml`](config.example.toml), which lists each with its
default; set only what you want different, or leave it empty to use the
defaults without writing a config file.

## Build

```sh
go build          # or
nix build         # or nix run
```

## Credits

The sleeping cat that shows up when a host is fully in sync is ASCII art by
Felix Lee.
