# Global hooks Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Executables in `<config dir>/hooks/` run for every workspace, wrapping the workspace's profile hooks.

**Architecture:** `internal/hooks` gains a global hook set that reuses `Profile`'s lookup and runner. `internal/cli` calls a single `runHooks` helper at each event, which applies the order rule. Nothing is recorded per workspace.

**Tech Stack:** Go (the module's version), testify `require`.

**Spec:** `docs/superpowers/specs/2026-11-27-global-hooks-design.md`

## Global Constraints

- Location `<config dir>/hooks/<event>`, where config dir is `cfg.Dir`, so `WORK_CONFIG` moves it.
- Global events: `post-start`, `pre-attach`, `pre-end`, `post-end`. A `session-command` or `list` file in `hooks/` is a user error naming the file: `<path>: session-command is profile-only` / `<path>: list is profile-only`.
- Order: on the way in (`post-start`, `pre-attach`) global first, then profile. On the way out (`pre-end`, `post-end`) profile first, then global.
- Contracts per hook, the same as profile hooks:
  - `post-start`: a failure rolls back, and the profile's `post-start` doesn't run after a global failure;
  - `pre-attach`: a failure aborts;
  - `pre-end`: a failure aborts, even with `--force`, and runs under `--dry-run`;
  - `post-end`: a failure is a warning, and the other `post-end` still runs.
- `WORK_PROFILE` for a global hook is the workspace's profile name, or empty.
- Tests: testify `require`, `t.Context()` where a context is needed, the existing `helpers_test.go` fixtures.
- Before each commit: `go test -race ./...`, `go vet ./...`, `gofmt -l .` empty, `golangci-lint run ./...` clean. Commit with the repo's configured identity. Don't push.

## Review Focus

- `work end` when the branch is unknown: global hooks still run, with `WORK_BRANCH` empty, and the existing profile refusal is unchanged (Task 2 test).
- A global hook file without an execute bit: an error for that event, like a profile's (Task 1 test).
- No `hooks/` directory at all: every command behaves exactly as today (Task 2 test: the existing suite passes unchanged).
- `--dry-run` end: the global `pre-end` runs and gets `WORK_DRY_RUN=1`; `post-end` doesn't run, and the dry-run output names the global `post-end` too (Task 2 test).

---

### Task 1: The global hook set

**Files:**
- Modify: `internal/hooks/hooks.go`
- Test: `internal/hooks/hooks_test.go`

**Interfaces:**
- Produces:
  - `func Global(configDir string) (*Profile, error)`: returns nil, nil when `<configDir>/hooks` doesn't exist. Otherwise it returns a `*Profile` with `Dir` set to that directory and an unexported `global` flag. It errors when `hooks/session-command` or `hooks/list` exists (the Global Constraints copy), or when `hooks` isn't a directory.
  - `Profile.Run`: for a global profile, `WORK_PROFILE` comes from the new `Env.Profile string` field (the workspace's profile name). For a regular profile it stays `p.Name`. `Env.Vars` reads the name from the caller as today.
  - `ExitError` message for a global hook: `global <event> hook failed: …`, instead of naming a profile.

- [ ] **Step 1: Write the failing tests**
  - `TestGlobalAbsent`: no `hooks` dir gives `nil, nil`.
  - `TestGlobalRejectsProfileOnlyEvents`: `hooks/session-command` gives an error containing `session-command is profile-only`; the same for `list`.
  - `TestGlobalRunsWithWorkspaceProfile`: the hook prints `$WORK_PROFILE`. With `Env.Profile = "jaunt"` the output is `jaunt`; empty gives an empty line.
  - `TestGlobalNotExecutable`: a `pre-end` without an execute bit errors on `Run`.
- [ ] **Step 2: Run** `go test -race ./internal/hooks/`. Expected: FAIL, `Global` undefined.
- [ ] **Step 3: Implement** `Global`, the `global` flag and `Env.Profile`.
- [ ] **Step 4: Run** `go test -race ./internal/hooks/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(hooks): global hook set`

### Task 2: Run global hooks from start, attach and end

**Files:**
- Modify: `internal/cli/profile.go`, `internal/cli/work.go`, `internal/cli/attach.go`, `internal/cli/workend.go`, `README.md`
- Test: `internal/cli/work_test.go`, `internal/cli/attach_test.go`, `internal/cli/workend_test.go`, `internal/cli/helpers_test.go` (a `writeGlobalHook` helper next to `writeHook`)

**Interfaces:**
- Consumes: `hooks.Global`, `Env.Profile` (Task 1).
- Produces:
  - `func globalHooks(cfg *config.Config) (*hooks.Profile, error)`: wraps `hooks.Global` and maps its errors to `userErr`/`sysErr` as `openProfile` does.
  - `func runHooks(global, profile *hooks.Profile, ev hooks.Event, env hooks.Env, stdout, stderr io.Writer) error`: applies the order rule and sets `env.Profile` from `profile`. For `post-end` it runs both, joins their errors and returns them, and the caller keeps printing them as a warning. For the other events it stops at the first failure.
  - Call sites:
    - `work start`: `post-start` runs for a workspace with or without a profile when global hooks exist. Rollback stays as today. Recording `workProfile` happens only with a profile.
    - `work attach`: `pre-attach`, including for a detached HEAD (global hooks need no branch).
    - `work end`: `pre-end` and `post-end`. When the branch is unknown, the global hooks still run with `WORK_BRANCH` empty, and the profile refusal is unchanged.
    - Dry-run output: one more line when a global `post-end` exists, `would run post-end hook (global)`.
  - README: a "Global hooks" subsection under Profiles. It covers the directory, the four events and the two refused ones, the order, the per-hook contracts, `WORK_PROFILE`, and a short example of a global `pre-end`.

- [ ] **Step 1: Write the failing tests** (each hook appends `<scope> <event>` to a log file the test reads)
  - `TestStartRunsGlobalWithoutProfile`: the log is `global post-start`.
  - `TestStartGlobalBeforeProfile`: the log is `global post-start`, then `jaunt post-start`.
  - `TestStartGlobalFailureSkipsProfileAndRollsBack`: the profile hook didn't run, and the worktree and branch are gone.
  - `TestAttachGlobalBeforeProfile`, `TestAttachGlobalWithDetachedHead`.
  - `TestEndProfileBeforeGlobal`: `pre-end`: profile, then global; `post-end`: profile, then global.
  - `TestEndGlobalPreEndFailureAborts`, even with `--force`, and the worktree still exists.
  - `TestEndGlobalPostEndFailureIsWarningAndProfileStillRuns`.
  - `TestEndDryRunRunsGlobalPreEnd`: `WORK_DRY_RUN=1` is seen, no `post-end` ran, and the output contains `would run post-end hook (global)`.
  - `TestEndUnknownBranchRunsGlobal`: with `--force` and no profile recorded, the global hooks ran with an empty `WORK_BRANCH`.
  - `TestGlobalProfileOnlyFileFailsCommand`: `hooks/list` makes `work start` fail with the copy.
- [ ] **Step 2: Run** `go test -race ./internal/cli/`. Expected: FAIL.
- [ ] **Step 3: Implement** `globalHooks`, `runHooks` and the call sites, and update the README.
- [ ] **Step 4: Run** `go test -race ./...`. Expected: PASS; all existing tests unchanged.
- [ ] **Step 5: Commit** `feat: global hooks`
