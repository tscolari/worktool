# Global hooks: design

Status: draft for review, 2026-11-27.

## Why

Some hooks should run for every workspace, whatever its profile. The first
one is `foyle`, which archives a workspace's agent conversations when the
work ends, with or without jaunt. Today a workspace runs at most one
profile's hooks, and a workspace without a profile runs none.

## Goals and non-goals

- Executables in `<config dir>/hooks/` run for every workspace, alongside the
  workspace's profile, if it has one.
- Non-goals: more than one profile per workspace; a global `session-command`
  or `list`.

## Approaches

- **A global hooks directory** *(chosen)*. It's one fixed place, needs nothing
  recorded per workspace, and needs no new flag.
- **Several profiles per workspace** (`--profile jaunt,foyle`). More general,
  but every workspace would have to opt in, and an archive that has to happen
  every time shouldn't depend on remembering a flag.

## Design

- **Location:** `<config dir>/hooks/<event>`, next to `profiles/`, so
  `WORK_CONFIG` moves it too. The rules are the same as for a profile: every
  hook is optional, and a file that isn't executable is an error.
- **Events:** `post-start`, `pre-attach`, `pre-end`, `post-end`.
  `session-command` and `list` stay profile-only. Two hooks can't both decide
  the session's command or own the list column. A `session-command` or `list`
  file in `hooks/` is an error, so a misplaced hook isn't quietly ignored.
- **Order:** global hooks wrap the profile's. On the way in (`post-start`,
  `pre-attach`) the global hook runs first. On the way out (`pre-end`,
  `post-end`) it runs last. A global `pre-end` therefore sees what the
  profile's `pre-end` left, for example jaunt's final sync, and runs before
  any `post-end` tears things down.
- **Contracts:** the same as a profile hook of the same event, applied to each
  hook on its own:
  - a non-zero `post-start` rolls back the worktree and branch; the profile's
    `post-start` doesn't run when the global one fails first;
  - a non-zero `pre-attach` aborts the attach;
  - a non-zero `pre-end` aborts the end, even with `--force`, and a global
    `pre-end` still runs under `--dry-run`;
  - a failing `post-end` is a warning, and the other `post-end` still runs.
  Cleaning up what a hook created stays that hook's job.
- **Environment:** the same variables. `WORK_PROFILE` is the workspace's
  profile, or empty when it has none.
- **Where they run:** the same as profile hooks: in the worktree, or in the
  main repository once the worktree is gone.

## Left to the builder

- Where the runner lives (`internal/hooks` gains a "global" profile-like value,
  most likely), and how tests drive it.
- README: a "Global hooks" subsection under Profiles.
