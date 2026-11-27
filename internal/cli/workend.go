package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/tscolari/worktool/internal/config"
	"github.com/tscolari/worktool/internal/gitx"
	"github.com/tscolari/worktool/internal/hooks"
	"github.com/tscolari/worktool/internal/tmuxx"
)

// RunWorkend executes the `work end` command.
func RunWorkend(force, dryRun bool, stdout, stderr io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return sysErr("load config: %v", err)
	}

	cwd, err := resolveWorkingDir()
	if err != nil {
		return sysErr("getwd: %v", err)
	}

	cwdResolved := resolvePathBestEffort(cwd)
	baseResolved, err := filepath.EvalSymlinks(cfg.WorktreeBase)
	if err != nil {
		baseResolved = cfg.WorktreeBase
	}

	if filepath.Dir(cwdResolved) != baseResolved {
		return userErr("workend must be run from inside a workspace under %s (cwd is %s)", cfg.WorktreeBase, cwd)
	}
	name := filepath.Base(cwdResolved)

	cwdExists := dirExists(cwdResolved)

	var branch, repoDir string

	if cwdExists {
		// Normal path: worktree directory still on disk.
		branch, err = gitx.BranchOfWorktree(cwd)
		if err != nil {
			return sysErr("read worktree HEAD: %v", err)
		}
		repoDir, err = gitx.CommonDir(cwd)
		if err != nil {
			return sysErr("locate main repo: %v", err)
		}
	} else {
		// Recovery path: the worktree directory was already removed (e.g. by
		// a previous work end while the shell was inside the directory).
		// Find the main repo through a sibling worktree and look up the
		// branch from git's worktree metadata.
		repoDir, err = repoDirFromSiblings(cfg.WorktreeBase, cwdResolved)
		if err != nil {
			return sysErr("locate main repo (worktree directory missing): %v", err)
		}
		branch, err = gitx.BranchOfWorktreeByPath(repoDir, cwdResolved)
		if err != nil {
			// Worktree entry is gone too — nothing left to clean up in git.
			branch = ""
		}
	}

	var profile *hooks.Profile
	if branch != "" {
		other, err := gitx.BranchCheckedOutElsewhere(repoDir, branch, cwd)
		if err != nil {
			return sysErr("check other worktrees: %v", err)
		}
		if other != "" {
			return userErr("branch %s is checked out at %s; remove that worktree first", branch, other)
		}

		// Read the profile now: `git branch -D` below deletes the branch's
		// config section, profile record included.
		if profile, err = workspaceProfile(cfg, repoDir, branch); err != nil {
			return err
		}

		if !force {
			unmerged, err := gitx.HasUnmergedCommits(repoDir, branch)
			if err != nil {
				return sysErr("check unmerged commits: %v", err)
			}
			if unmerged {
				return userErr("branch %s has unmerged commits vs upstream; pass --force to delete anyway", branch)
			}
		}
	} else if !force && profilesConfigured(cfg) {
		// Without the branch there is no way to know whether the workspace
		// had a profile, and tearing down without its hooks could skip
		// whatever they guard. With no profiles at all there's nothing to
		// skip, and end behaves as it always did.
		return userErr("cannot find the branch of %s (worktree already gone), so its profile hooks can't run; pass --force to clean up anyway", cwd)
	}

	global, err := globalHooks(cfg)
	if err != nil {
		return err
	}

	// Global hooks need no branch: with the branch unknown they still run,
	// with WORK_BRANCH empty.
	env := hooks.Env{Name: name, Branch: branch, Path: filepath.Join(cfg.WorktreeBase, name), Repo: repoDir}
	preEnv := env
	preEnv.Extra = map[string]string{"WORK_FORCE": flag(force), "WORK_DRY_RUN": flag(dryRun)}
	if err := runHooks(global, profile, hooks.PreEnd, preEnv, stdout, stderr); err != nil {
		return err
	}

	if dryRun {
		fmt.Fprintf(stdout, "would kill tmux session: %s\n", name)
		if cwdExists {
			fmt.Fprintf(stdout, "would remove worktree:   %s\n", cwd)
		} else {
			fmt.Fprintf(stdout, "would prune worktree:    %s (directory already removed)\n", cwd)
		}
		if branch != "" {
			fmt.Fprintf(stdout, "would delete branch:     %s\n", branch)
		}
		// Announce post-end by the rule the real run uses; a hook it would
		// fail on is a warning, as it would be then.
		if profile != nil {
			announcePostEnd(*profile, "profile "+profile.Name, stdout, stderr)
		}
		if global != nil {
			announcePostEnd(*global, "global", stdout, stderr)
		}
		return nil
	}

	// Remove the worktree and branch before touching tmux. When workend is run
	// from inside the session it's about to kill, killing the session sends
	// SIGHUP to this process; doing the git cleanup first guarantees it
	// completes regardless.
	if cwdExists {
		if err := gitx.WorktreeRemove(repoDir, cwd); err != nil {
			return sysErr("remove worktree: %v", err)
		}
	} else {
		// Directory is already gone; prune stale worktree metadata.
		if err := gitx.WorktreePrune(repoDir); err != nil {
			return sysErr("prune worktrees: %v", err)
		}
	}

	if branch != "" {
		if err := gitx.BranchDelete(repoDir, branch); err != nil {
			return sysErr("delete branch: %v", err)
		}
	}

	// post-end runs once the workspace is gone and before tmux, which may
	// take this process down with the session. Each failed hook is its own
	// warning.
	if err := runHooks(global, profile, hooks.PostEnd, env, stdout, stderr); err != nil {
		for _, line := range strings.Split(err.Error(), "\n") {
			fmt.Fprintf(stderr, "warning: %s\n", line)
		}
	}

	// Kill the tmux session last. This may terminate the current process if
	// workend was launched from within that session, so nothing important
	// should follow it.
	if tmuxx.Installed() {
		has, err := tmuxx.HasSession(name)
		if err != nil {
			return sysErr("check tmux session: %v", err)
		}
		if has {
			if err := tmuxx.KillSession(name); err != nil {
				fmt.Fprintf(stderr, "warning: kill tmux session %s: %v\n", name, err)
			}
		}
	}

	return nil
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return ""
}

// announcePostEnd prints the dry run's "would run" line for p's post-end
// hook when the real run would run it, and a warning when it would fail.
func announcePostEnd(p hooks.Profile, label string, stdout, stderr io.Writer) {
	ok, err := p.Has(hooks.PostEnd)
	if err != nil {
		fmt.Fprintf(stderr, "warning: %v\n", err)
		return
	}
	if ok {
		fmt.Fprintf(stdout, "would run post-end hook (%s)\n", label)
	}
}

// resolveWorkingDir returns the current working directory. When os.Getwd
// fails (e.g. the directory has been removed from disk), it falls back to
// the PWD environment variable which the shell keeps set.
func resolveWorkingDir() (string, error) {
	cwd, err := os.Getwd()
	if err == nil {
		return cwd, nil
	}
	if pwd := os.Getenv("PWD"); pwd != "" {
		return pwd, nil
	}
	return "", err
}

// resolvePathBestEffort resolves symlinks in path. When the final component
// does not exist (e.g. a deleted worktree directory), it resolves the parent
// and reattaches the base name so comparisons with the resolved WorktreeBase
// still work.
func resolvePathBestEffort(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err == nil {
		return filepath.Join(parent, filepath.Base(path))
	}
	return filepath.Clean(path)
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// repoDirFromSiblings discovers the main repository directory by running
// git commands from a sibling worktree that still exists under base.
func repoDirFromSiblings(base, skipPath string) (string, error) {
	entries, err := os.ReadDir(base)
	if err != nil {
		return "", fmt.Errorf("read worktree base %s: %w", base, err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(base, e.Name())
		if p == skipPath {
			continue
		}
		dir, err := gitx.CommonDir(p)
		if err == nil {
			return dir, nil
		}
	}
	return "", fmt.Errorf("no sibling worktree found under %s; cannot locate main repository", base)
}
