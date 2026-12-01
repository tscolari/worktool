# WORK

[![CI](https://github.com/tscolari/worktool/actions/workflows/ci.yml/badge.svg)](https://github.com/tscolari/worktool/actions/workflows/ci.yml)

{Worktree, Tmux session} Manager

## The flow

They assist me with how I like to work in a codebase:

1. From inside the repository I want to work on
2. Create a new branch, prefixed with my handler, the ticket code and followed by a small description
3. Create a worktree for that branch and jump into it
4. Create a new tmux session, named after the ticket code and description
5. Jump into the session and start working

With a quick tear down
1. Delete the branch / worktree and tmux session

---

## With the tool

1. `cd ./codebase`
2. `work start TKT-1234/creating-api-mocks`
3. ... work
4. `work end` (from the worktree dir)

And to get back into it later, from anywhere:

```
work list                                # what exists, and what has a live session
work attach TKT-1234-creating-api-mocks  # jump in (creating the session if it's gone)
```

## Names

One argument drives everything. `work start TKT-1234/creating-api-mocks` gives you:

| | |
|---|---|
| branch | `<branch_prefix>/TKT-1234/creating-api-mocks` |
| worktree dir | `<worktree_base>/TKT-1234-creating-api-mocks` |
| tmux session | `TKT-1234-creating-api-mocks` |

The **workspace name** is the argument with the slash swapped for a dash:
`TKT-1234-creating-api-mocks`. That single name is what `list`, `attach` and `end` work
with — only `start` takes the slashed form.

## Commands

### `work start TICKET/kebab-description`

Creates the branch (from the current HEAD), the worktree, and the tmux session, then drops
you into it. Run it from inside the repository you want to branch from.

It refuses if the branch already exists, or if the worktree path is already taken — in both
cases it tells you the path to `cd` into instead.

If you're already inside tmux it creates the session detached and switches your client to
it. If you're not, it replaces itself with `tmux new-session`. Either way you end up in the
new workspace. If tmux isn't installed at all, you still get the branch and worktree, with
a warning that the session was skipped.

Flags:
- `--from <ref>` — start the branch at `<ref>` instead of HEAD, e.g.
  `work start TKT-1234/backport --from origin/branch/v18`. It saves you a `reset --hard`
  once you're inside the worktree. Nothing is fetched, so the ref is used exactly as it is
  locally; `git fetch` first if it might be stale. The new branch gets no upstream, even
  when `<ref>` is a remote branch, so a plain `git push` can't land on the base by
  accident.
- `--profile <name>` — run a [profile](#profiles)'s hooks for this workspace. The choice
  is recorded on the branch, and `attach`, `list` and `end` pick it up from there without
  the flag.

### `work attach <workspace-name>`

The everyday way back into a workspace. It takes the workspace name (the dashed form) and
works **from anywhere** — no need to `cd` into the repo or the worktree first.

If a session for that workspace is running, you get connected to it. If there isn't one, it
creates one rooted at the worktree and says so. That's the whole trick: reconnecting to
live work and restoring work whose session is gone are the same command.

```
work attach TKT-1234-creating-api-mocks
```

Which makes recovering after a reboot a non-event — tmux sessions don't survive one, but
worktrees and branches do, so `work list` still shows everything and `attach` puts the
sessions back one at a time as you need them.

Details:

- Inside tmux it switches your client; outside tmux it attaches. Both do the right thing.
- It never creates worktrees. The workspace directory has to already exist under
  `worktree_base`, otherwise it errors out.
- Without tmux installed, it falls back to printing the `cd` path.
- Workspace names tab-complete (see [completion](#work-completion-bashzshfish)), so the
  dashed name is cheap to type.

### `work list`

Every workspace under `worktree_base`, with its branch and whether a tmux session exists:

```
TKT-1234-creating-api-mocks   tscolari/TKT-1234/creating-api-mocks   [session]
TKT-5678-flaky-consumer-test  tscolari/TKT-5678/flaky-consumer-test  [no session]
```

Prints `no active workspaces` when there's nothing there. If tmux isn't installed the
session column is dropped entirely.

### `work end`

Tears the current workspace down: worktree, branch, and tmux session. Run it from inside
the workspace directory — it refuses to run anywhere else.

It reads the branch from the worktree's HEAD rather than re-deriving it from the directory
name, so it stays correct even if things drift. Before deleting anything it checks that:

- the branch isn't checked out in another worktree (if it is, remove that one first);
- the branch has no commits missing from its upstream — pass `--force` to delete anyway.
  A branch with no upstream configured, which is the normal case for fresh work, passes
  this check.

If the workspace has a [profile](#profiles), its `pre-end` hook runs after these checks
and can refuse the teardown, and so can a [global](#global-hooks) `pre-end`. `--force`
doesn't skip them; the hook sees `WORK_FORCE=1` and decides for itself.

When the worktree directory is already gone and its branch can no longer be found, `end`
can't tell whether the workspace had a profile. If you have any profiles, it refuses unless
you pass `--force`; without profiles it cleans up as it always did.

Flags:
- `--force` — skip the unmerged-commits check (and allow the cleanup above)
- `--dry-run` — print what would happen without doing anything

### `work cleanup-branches`

Deletes local branches already merged into the repository's default branch. The default
branch is read from `refs/remotes/origin/HEAD`, falling back to `main` then `master`.

It lists the candidates and asks before deleting:

```
work cleanup-branches
work cleanup-branches --yes        # or -y, to skip the prompt
```

This touches branches only — it doesn't remove worktrees or kill sessions. Use `work end`
for that.

### `work completion bash|zsh|fish`

Prints the shell completion script, which is what makes workspace names tab-complete for
`work attach`. Add `eval "$(work completion zsh)"` (or `bash`, `fish`) to your shell rc.
Not needed if you installed via Nix — those completions are installed as real files.

### Also

`work --help` (and `work <command> --help`) for usage, `work --version` for the version.

## Requirements

`git` is required. `tmux` is optional: without it you still get worktree and branch
management, and `list` still works — you just lose the session handling and the session
column.

---

## Configuration

`~/.config/work/config`, or any path you point `WORK_CONFIG` at.

```
worktree_base=~/inflight
branch_prefix=myname
```

Both keys are optional:

- **`worktree_base`** — where worktrees get created. Defaults to `~/worktrees`. A leading
  `~` is expanded.
- **`branch_prefix`** — the first segment of every branch name. Defaults to
  `git config user.name`, lowercased with spaces turned into hyphens, falling back to
  `whoami`.

The format is one `key=value` per line. Blank lines and `#` comments are ignored, and an
unknown key is an error rather than something silently skipped. See
[`config.example`](./config.example).

---

## Hooks

Hooks let a workspace do more than branch + worktree + tmux, without teaching worktool
what that "more" is. A hook is an executable named after the event it handles, and
worktool runs it at that point in the workspace's life. There are two places they come
from:

- **[Global hooks](#global-hooks)** in `~/.config/work/hooks/` run for every workspace.
  This is where something that must always happen goes, like archiving a workspace's
  notes before `end` deletes it.
- **[Profiles](#profiles)** in `~/.config/work/profiles/<name>/` run only for the
  workspaces you start with `--profile <name>`, for example a profile that runs the
  workspace's agent on a remote machine.

```
~/.config/work/
  config
  hooks/                 # every workspace
    post-start
    pre-attach
    pre-end
    post-end
  profiles/<name>/       # workspaces started with --profile <name>
    post-start
    pre-attach
    session-command
    list
    pre-end
    post-end
```

Both directories sit next to the config file, so `WORK_CONFIG` moves them too. Every
hook is optional, but a hook file that isn't executable is an error, not something
quietly skipped. A workspace with no profile and no `hooks/` directory behaves exactly as
worktool always did.

### Events

| hook | runs | contract | global |
|---|---|---|---|
| `post-start` | in `start`, after the worktree exists, before tmux | A non-zero exit rolls the worktree and branch back. Cleaning up what the hook itself created is up to the hook. | yes |
| `pre-attach` | on every `attach`, before tmux is touched | A non-zero exit aborts `attach`. | yes |
| `session-command` | when `start` or `attach` creates a tmux session | The first line of stdout becomes the session's command; empty means your default shell. Not run when `attach` finds a live session. | no |
| `list` | once per profile in `work list` | Gets every workspace of the profile in `WORK_NAMES`, prints `name<TAB>annotation` lines, appended as a last column. A failure is a warning. | no |
| `pre-end` | in `end`, after worktool's checks, before anything is deleted | A non-zero exit aborts `end`, even with `--force`. Under `--dry-run` it runs and must not change anything. | yes |
| `post-end` | in `end`, after the worktree and branch are gone, before the tmux session is killed | For teardown. A failure is a warning. | yes |

When a workspace has both, the global hook wraps the profile's. On the way in
(`post-start`, `pre-attach`) the global one runs first. On the way out (`pre-end`,
`post-end`) it runs last, so a global `pre-end` sees what the profile's `pre-end` left
and runs before any `post-end` tears things down. Each hook keeps its event's contract on
its own:

- `post-start`: a failure rolls the workspace back, and the profile's `post-start`
  doesn't run after a failed global one;
- `pre-attach` and `pre-end`: the first failure stops the command, and the next hook
  doesn't run;
- `post-end`: a failure is a warning, and the other `post-end` still runs.

Leaving a workspace can mean a detach (the session stays and the next `attach` just
switches to it) or an exit (the session ends and the next `attach` creates a new one).
`session-command` only sees the second, so anything that has to happen on every return
belongs in `pre-attach`.

### Environment

Hooks inherit your environment, your terminal (except `session-command` and `list`,
whose stdout is read), and these variables. `WORK_NAME`, `WORK_BRANCH`, `WORK_PATH` and
`WORK_REPO` are left out when they would be empty, so a `set -u` script should read them
with a default (`${WORK_BRANCH:-}`). The others are always set, possibly empty.

| variable | value |
|---|---|
| `WORK_PROFILE` | the profile name; for a global hook, the workspace's profile, or empty when it has none or when `end` can't tell |
| `WORK_NAME` | workspace name, e.g. `TKT-1234-creating-api-mocks` |
| `WORK_BRANCH` | the full branch name |
| `WORK_PATH` | the worktree path |
| `WORK_REPO` | the main repository directory |
| `WORK_BASE_REF`, `WORK_BASE_COMMIT` | `post-start` only: the base's full ref name (empty for a bare SHA or a detached HEAD) and its commit |
| `WORK_FORCE`, `WORK_DRY_RUN` | `pre-end` only: `1` or empty |
| `WORK_NAMES` | `list` only, instead of the workspace variables: one workspace name per line |

A hook runs inside the worktree, or in the main repository once the worktree is gone
(`post-end`, and `end`'s recovery path).

### Global hooks

Put an executable in `~/.config/work/hooks/` and it runs for every workspace, with or
without a profile. Nothing is recorded per workspace and there's no flag to pass: adding
or removing the file is the whole setup.

Only `post-start`, `pre-attach`, `pre-end` and `post-end` can be global. Two hooks can't
both pick the session's command or own the list column, so `session-command` and `list`
stay profile-only. A `session-command` or `list` file in `hooks/` makes `start`,
`attach` and `end` fail, so a misplaced hook isn't quietly ignored.

A global `pre-end` also runs on `end`'s recovery path, when the worktree directory is
already gone. If the branch can still be found it gets the usual variables. If it can't,
`WORK_BRANCH` is unset and `WORK_PROFILE` is empty. With profiles configured, that
unknown-branch `end` still refuses without `--force`, since a profile's hooks can't run.
Write a global `pre-end` with that path in mind:

- `WORK_PATH` is always set, but the directory may no longer exist;
- `WORK_BRANCH` may be unset;
- a failure blocks `end` even with `--force`, so a hook that can't cope leaves the
  workspace stuck until you fix or remove the hook;
- make it idempotent. It runs again when you retry an `end` that failed after it.

For example, a global `pre-end` that archives the workspace's notes before anything is
deleted. If the copy fails, the non-zero exit keeps the workspace:

```sh
#!/bin/sh
# ~/.config/work/hooks/pre-end
[ -n "${WORK_DRY_RUN:-}" ] && exit 0
[ -d "$WORK_PATH/.notes" ] || exit 0
mkdir -p "$HOME/archive/$WORK_NAME" && cp -R "$WORK_PATH/.notes" "$HOME/archive/$WORK_NAME/"
```

### Profiles

A profile is a named set of hooks for the workspaces that ask for it. Its name matches
`^[a-z0-9][a-z0-9-]*$`, and it can use all six events.

You opt in per workspace with `work start --profile <name>`. worktool records the name in
the main repo's config as `branch.<branch>.workProfile`, so `attach`, `list` and `end`
find it again without the flag. A workspace without it runs no profile hooks, only the
global ones if you have any. A recorded profile whose directory is gone is an error, not
something skipped: carrying on without its hooks could skip whatever they guard.

---

## Install

### Nix

```
nix run github:tscolari/worktool -- start TKT-1234/creating-api-mocks   # try it
nix profile install github:tscolari/worktool                            # keep it
```

As a flake input, with the Home Manager module:

```nix
{
  inputs.worktool.url = "github:tscolari/worktool";

  # ... then in your Home Manager config:
  imports = [ inputs.worktool.homeManagerModules.default ];

  programs.work = {
    enable = true;
    worktreeBase = "~/inflight";
    branchPrefix = "tscolari";
  };
}
```

That installs the binary and writes `~/.config/work/config` for you. There is
also `nixosModules.default` (`programs.work.enable`) for a system-wide install,
and an `overlays.default` exposing `pkgs.work`.

Shell completions are installed as real files, so Nix users don't need the
`eval` line above.

### Prebuilt binary

Grab a tarball for your platform from the
[releases page](https://github.com/tscolari/worktool/releases) — linux and
darwin, amd64 and arm64. Each archive contains the `work` binary,
`config.example`, and shell completions under `completions/`.

```
tar xzf work_*_linux_amd64.tar.gz
install -m755 work ~/.local/bin/work
```

### Go

```
go install github.com/tscolari/worktool/cmd/work@latest
```
