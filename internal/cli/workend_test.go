package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tscolari/worktool/internal/gitx"
	"github.com/tscolari/worktool/internal/hooks"
)

func TestEndPreEndBlocks(t *testing.T) {
	tests := []struct {
		name      string
		force     bool
		wantForce string
	}{
		{name: "without --force", force: false, wantForce: "\n"},
		{name: "--force still asks the hook", force: true, wantForce: "1\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clone := newClone(t)
			cfgDir, base := setupConfig(t)
			logDir := hookLog(t)
			writeHook(t, cfgDir, "remote", hooks.PreEnd, `echo "$WORK_FORCE" > "$HOOK_LOG/pre-end"; exit 1`)
			path := startWorkspace(t, clone, base, StartOptions{Profile: "remote"})
			t.Chdir(path)

			err := RunWorkend(tt.force, false, &strings.Builder{}, &strings.Builder{})

			requireCode(t, err, 1)
			require.DirExists(t, path, "worktree removed although pre-end refused")
			ok, _ := gitx.BranchExists(clone, testBranch)
			require.True(t, ok, "branch deleted although pre-end refused")
			require.Equal(t, tt.wantForce, readFile(t, filepath.Join(logDir, "pre-end")), "pre-end WORK_FORCE")
		})
	}
}

func TestEndDryRun(t *testing.T) {
	clone := newClone(t)
	cfgDir, base := setupConfig(t)
	logDir := hookLog(t)
	writeHook(t, cfgDir, "remote", hooks.PreEnd, `echo "$WORK_DRY_RUN" > "$HOOK_LOG/pre-end"`)
	writeHook(t, cfgDir, "remote", hooks.PostEnd, `echo ran > "$HOOK_LOG/post-end"`)
	path := startWorkspace(t, clone, base, StartOptions{Profile: "remote"})
	t.Chdir(path)

	var stdout strings.Builder
	require.NoError(t, RunWorkend(false, true, &stdout, &strings.Builder{}))

	require.Equal(t, "1\n", readFile(t, filepath.Join(logDir, "pre-end")), "pre-end WORK_DRY_RUN")
	require.DirExists(t, path, "dry run removed the worktree")
	require.NoFileExists(t, filepath.Join(logDir, "post-end"), "post-end ran during a dry run")
	require.Contains(t, stdout.String(), "would run post-end hook (profile remote)")
}

func TestEndPostEndAfterGitBeforeTmux(t *testing.T) {
	clone := newClone(t)
	cfgDir, base := setupConfig(t)
	logDir := hookLog(t)
	writeHook(t, cfgDir, "remote", hooks.PostEnd,
		`echo "$WORK_PROFILE" > "$HOOK_LOG/post-end"; if [ -e "$WORK_PATH" ]; then echo present; else echo absent; fi >> "$HOOK_LOG/post-end"`)
	path := startWorkspace(t, clone, base, StartOptions{Profile: "remote"})
	log := fakeTmux(t, true)
	t.Setenv("FAKE_TMUX_WATCH", filepath.Join(logDir, "post-end"))
	t.Chdir(path)

	require.NoError(t, RunWorkend(false, false, &strings.Builder{}, &strings.Builder{}))

	ok, _ := gitx.BranchExists(clone, testBranch)
	require.False(t, ok, "branch not deleted")
	require.Equal(t, "remote\nabsent\n", readFile(t, filepath.Join(logDir, "post-end")),
		"post-end should see profile remote and the worktree already gone")
	calls := tmuxLog(t, log)
	require.NotEmpty(t, calls, "no tmux calls")
	require.Equal(t, "kill-session -t T-1-x watched=yes", calls[len(calls)-1], "want kill-session after post-end ran")
}

func TestEndPostEndFailureWarns(t *testing.T) {
	clone := newClone(t)
	cfgDir, base := setupConfig(t)
	writeHook(t, cfgDir, "remote", hooks.PostEnd, "exit 1")
	path := startWorkspace(t, clone, base, StartOptions{Profile: "remote"})
	t.Chdir(path)

	var stderr strings.Builder
	require.NoError(t, RunWorkend(false, false, &strings.Builder{}, &stderr), "post-end failure must not fail end")
	require.Contains(t, stderr.String(), "warning:")
}

func TestEndProfileDirGone(t *testing.T) {
	clone := newClone(t)
	cfgDir, base := setupConfig(t)
	writeHook(t, cfgDir, "remote", hooks.PreEnd, "exit 0")
	path := startWorkspace(t, clone, base, StartOptions{Profile: "remote"})
	require.NoError(t, os.RemoveAll(filepath.Join(cfgDir, "profiles", "remote")))
	t.Chdir(path)

	err := RunWorkend(true, false, &strings.Builder{}, &strings.Builder{})

	requireCode(t, err, 1)
	require.DirExists(t, path, "worktree removed although its profile can't be loaded")
}

// orphanWorkspace creates T-1-x plus a sibling (so end can still find the
// main repo), then removes and prunes T-1-x behind end's back, leaving the
// shell in a directory whose branch can't be resolved. It returns the path.
func orphanWorkspace(t *testing.T) string {
	t.Helper()
	clone := newClone(t)
	_, base := setupConfig(t)
	path := startWorkspace(t, clone, base, StartOptions{})
	require.NoError(t, RunWork([]string{"T-2/y"}, StartOptions{}, &strings.Builder{}, &strings.Builder{}), "RunWork sibling")
	t.Chdir(path)
	t.Setenv("PWD", path)
	git(t, clone, "worktree", "remove", "--force", path)
	git(t, clone, "worktree", "prune")
	return path
}

func TestEndRecoveryUnknownBranch(t *testing.T) {
	path := orphanWorkspace(t)
	// Profiles exist, so the orphan might have had one.
	writeHook(t, filepath.Dir(os.Getenv("WORK_CONFIG")), "remote", hooks.PreEnd, "exit 0")

	err := RunWorkend(false, false, &strings.Builder{}, &strings.Builder{})
	msg := requireCode(t, err, 1)
	require.Contains(t, msg, path, "error should name the stale path")

	require.NoError(t, RunWorkend(true, false, &strings.Builder{}, &strings.Builder{}), "--force on the recovery path")
}

// Without any profiles, no hook could have been skipped: the recovery path
// behaves as it did before profiles existed.
func TestEndRecoveryNoProfilesUnchanged(t *testing.T) {
	orphanWorkspace(t)

	require.NoError(t, RunWorkend(false, false, &strings.Builder{}, &strings.Builder{}))
}

func TestEndProfileBeforeGlobal(t *testing.T) {
	clone := newClone(t)
	cfgDir, base := setupConfig(t)
	logDir := hookLog(t)
	for _, ev := range []hooks.Event{hooks.PreEnd, hooks.PostEnd} {
		writeHook(t, cfgDir, "jaunt", ev, logLine("jaunt", ev))
		writeGlobalHook(t, cfgDir, ev, logLine("global", ev))
	}
	path := startWorkspace(t, clone, base, StartOptions{Profile: "jaunt"})
	t.Chdir(path)

	require.NoError(t, RunWorkend(false, false, &strings.Builder{}, &strings.Builder{}))

	require.Equal(t, []string{"jaunt pre-end", "global pre-end", "jaunt post-end", "global post-end"}, orderLog(t, logDir))
	ok, _ := gitx.BranchExists(clone, testBranch)
	require.False(t, ok, "branch not deleted")
}

func TestEndGlobalPreEndFailureAborts(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run(map[bool]string{false: "without --force", true: "with --force"}[force], func(t *testing.T) {
			clone := newClone(t)
			cfgDir, base := setupConfig(t)
			logDir := hookLog(t)
			writeGlobalHook(t, cfgDir, hooks.PreEnd, "exit 1")
			writeGlobalHook(t, cfgDir, hooks.PostEnd, logLine("global", hooks.PostEnd))
			path := startWorkspace(t, clone, base, StartOptions{})
			t.Chdir(path)

			err := RunWorkend(force, false, &strings.Builder{}, &strings.Builder{})

			msg := requireCode(t, err, 1)
			require.Contains(t, msg, "global pre-end hook failed")
			require.DirExists(t, path, "worktree removed although the global pre-end refused")
			ok, _ := gitx.BranchExists(clone, testBranch)
			require.True(t, ok, "branch deleted although the global pre-end refused")
			require.Empty(t, orderLog(t, logDir), "post-end ran although the global pre-end refused")
		})
	}
}

func TestEndGlobalPostEndFailureIsWarningAndProfileStillRuns(t *testing.T) {
	clone := newClone(t)
	cfgDir, base := setupConfig(t)
	logDir := hookLog(t)
	writeHook(t, cfgDir, "jaunt", hooks.PostEnd, logLine("jaunt", hooks.PostEnd)+"; exit 1")
	writeGlobalHook(t, cfgDir, hooks.PostEnd, logLine("global", hooks.PostEnd)+"; exit 1")
	path := startWorkspace(t, clone, base, StartOptions{Profile: "jaunt"})
	t.Chdir(path)

	var stderr strings.Builder
	require.NoError(t, RunWorkend(false, false, &strings.Builder{}, &stderr), "post-end failures must not fail end")

	require.Equal(t, []string{"jaunt post-end", "global post-end"}, orderLog(t, logDir))
	require.Contains(t, stderr.String(), "warning:")
	require.Contains(t, stderr.String(), "post-end hook (profile jaunt) failed")
	require.Contains(t, stderr.String(), "global post-end hook failed")
}

func TestEndDryRunRunsGlobalPreEnd(t *testing.T) {
	clone := newClone(t)
	cfgDir, base := setupConfig(t)
	logDir := hookLog(t)
	writeGlobalHook(t, cfgDir, hooks.PreEnd, `echo "$WORK_DRY_RUN" > "$HOOK_LOG/pre-end"`)
	writeGlobalHook(t, cfgDir, hooks.PostEnd, logLine("global", hooks.PostEnd))
	path := startWorkspace(t, clone, base, StartOptions{})
	t.Chdir(path)

	var stdout strings.Builder
	require.NoError(t, RunWorkend(false, true, &stdout, &strings.Builder{}))

	require.Equal(t, "1\n", readFile(t, filepath.Join(logDir, "pre-end")), "global pre-end WORK_DRY_RUN")
	require.DirExists(t, path, "dry run removed the worktree")
	require.Empty(t, orderLog(t, logDir), "post-end ran during a dry run")
	require.Contains(t, stdout.String(), "would run post-end hook (global)")
	require.NotContains(t, stdout.String(), "(profile", "no profile post-end to announce")
}

func TestEndUnknownBranchRunsGlobal(t *testing.T) {
	path := orphanWorkspace(t)
	cfgDir := filepath.Dir(os.Getenv("WORK_CONFIG"))
	logDir := hookLog(t)
	for _, ev := range []hooks.Event{hooks.PreEnd, hooks.PostEnd} {
		writeGlobalHook(t, cfgDir, ev, logLine("global", ev)+`; echo "[$WORK_BRANCH]" >> "$HOOK_LOG/branch"`)
	}

	require.NoError(t, RunWorkend(true, false, &strings.Builder{}, &strings.Builder{}), "--force on the recovery path")

	require.Equal(t, []string{"global pre-end", "global post-end"}, orderLog(t, logDir))
	require.Equal(t, "[]\n[]\n", readFile(t, filepath.Join(logDir, "branch")), "WORK_BRANCH on the recovery path")
	require.NoDirExists(t, path)
}

// Global hooks alone don't trigger the unknown-branch refusal: that guards
// profile hooks, and the global ones run either way.
func TestEndUnknownBranchGlobalOnlyNeedsNoForce(t *testing.T) {
	orphanWorkspace(t)
	cfgDir := filepath.Dir(os.Getenv("WORK_CONFIG"))
	logDir := hookLog(t)
	writeGlobalHook(t, cfgDir, hooks.PreEnd, logLine("global", hooks.PreEnd))

	require.NoError(t, RunWorkend(false, false, &strings.Builder{}, &strings.Builder{}))

	require.Equal(t, []string{"global pre-end"}, orderLog(t, logDir))
}

// The dry run announces a post-end hook only when the real run would run it:
// a missing file or a dangling symlink is no hook.
func TestEndDryRunAnnouncesOnlyRunnablePostEnd(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, dir string)
		want  bool
	}{
		{name: "executable", setup: func(t *testing.T, dir string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, string(hooks.PostEnd)), []byte("#!/bin/sh\n"), 0o755))
		}, want: true},
		{name: "missing", setup: func(*testing.T, string) {}},
		{name: "dangling symlink", setup: func(t *testing.T, dir string) {
			require.NoError(t, os.Symlink(filepath.Join(dir, "nowhere"), filepath.Join(dir, string(hooks.PostEnd))))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clone := newClone(t)
			cfgDir, base := setupConfig(t)
			// pre-end hooks keep both directories in place for every case.
			writeHook(t, cfgDir, "jaunt", hooks.PreEnd, "exit 0")
			writeGlobalHook(t, cfgDir, hooks.PreEnd, "exit 0")
			tt.setup(t, filepath.Join(cfgDir, "profiles", "jaunt"))
			tt.setup(t, filepath.Join(cfgDir, "hooks"))
			path := startWorkspace(t, clone, base, StartOptions{Profile: "jaunt"})
			t.Chdir(path)

			var stdout strings.Builder
			require.NoError(t, RunWorkend(false, true, &stdout, &strings.Builder{}))

			check := require.NotContains
			if tt.want {
				check = require.Contains
			}
			check(t, stdout.String(), "would run post-end hook (profile jaunt)")
			check(t, stdout.String(), "would run post-end hook (global)")
		})
	}
}

// A post-end the real run would fail on is a warning in the dry run too.
func TestEndDryRunWarnsOnNonExecutablePostEnd(t *testing.T) {
	clone := newClone(t)
	cfgDir, base := setupConfig(t)
	writeHook(t, cfgDir, "jaunt", hooks.PreEnd, "exit 0")
	require.NoError(t, os.WriteFile(filepath.Join(cfgDir, "profiles", "jaunt", string(hooks.PostEnd)), []byte("#!/bin/sh\n"), 0o644))
	path := startWorkspace(t, clone, base, StartOptions{Profile: "jaunt"})
	t.Chdir(path)

	var stdout, stderr strings.Builder
	require.NoError(t, RunWorkend(false, true, &stdout, &stderr))

	require.NotContains(t, stdout.String(), "would run post-end hook")
	require.Contains(t, stderr.String(), "warning:")
	require.Contains(t, stderr.String(), "not an executable file")
}

// The worktree directory is gone but git still knows its branch: the profile
// and global hooks run in the main repo with WORK_BRANCH set.
func TestEndWorktreeDirGoneBranchKnownRunsHooksInRepo(t *testing.T) {
	clone := newClone(t)
	cfgDir, base := setupConfig(t)
	logDir := hookLog(t)
	for _, ev := range []hooks.Event{hooks.PreEnd, hooks.PostEnd} {
		body := `; echo "[$WORK_BRANCH] $(pwd -P)" >> "$HOOK_LOG/where"`
		writeHook(t, cfgDir, "jaunt", ev, logLine("jaunt", ev)+body)
		writeGlobalHook(t, cfgDir, ev, logLine("global", ev)+body)
	}
	path := startWorkspace(t, clone, base, StartOptions{Profile: "jaunt"})
	require.NoError(t, RunWork([]string{"T-2/y"}, StartOptions{}, &strings.Builder{}, &strings.Builder{}), "RunWork sibling")
	t.Chdir(path)
	t.Setenv("PWD", path)
	require.NoError(t, os.RemoveAll(path))

	require.NoError(t, RunWorkend(false, false, &strings.Builder{}, &strings.Builder{}))

	require.Equal(t, []string{"jaunt pre-end", "global pre-end", "jaunt post-end", "global post-end"}, orderLog(t, logDir))
	repo, err := filepath.EvalSymlinks(clone)
	require.NoError(t, err)
	line := "[" + testBranch + "] " + repo + "\n"
	require.Equal(t, strings.Repeat(line, 4), readFile(t, filepath.Join(logDir, "where")))
	ok, _ := gitx.BranchExists(clone, testBranch)
	require.False(t, ok, "branch not deleted")
}

// A failing profile pre-end aborts end before the global pre-end runs.
func TestEndProfilePreEndFailureSkipsGlobal(t *testing.T) {
	clone := newClone(t)
	cfgDir, base := setupConfig(t)
	logDir := hookLog(t)
	writeHook(t, cfgDir, "jaunt", hooks.PreEnd, logLine("jaunt", hooks.PreEnd)+"; exit 1")
	writeGlobalHook(t, cfgDir, hooks.PreEnd, logLine("global", hooks.PreEnd))
	writeGlobalHook(t, cfgDir, hooks.PostEnd, logLine("global", hooks.PostEnd))
	path := startWorkspace(t, clone, base, StartOptions{Profile: "jaunt"})
	t.Chdir(path)

	err := RunWorkend(false, false, &strings.Builder{}, &strings.Builder{})

	msg := requireCode(t, err, 1)
	require.Contains(t, msg, "pre-end hook (profile jaunt) failed")
	require.Equal(t, []string{"jaunt pre-end"}, orderLog(t, logDir))
	require.DirExists(t, path, "worktree removed although the profile pre-end refused")
	ok, _ := gitx.BranchExists(clone, testBranch)
	require.True(t, ok, "branch deleted although the profile pre-end refused")
}
