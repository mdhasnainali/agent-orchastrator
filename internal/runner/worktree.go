package runner

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Repo layouts. A bare repo is a .git folder with one worktree folder per branch next to it (made with worktrunk).
const (
	LayoutBare  = "bare"
	LayoutClone = "clone"
)

// sh runs a program in dir and returns its output.
func sh(dir string, timeout time.Duration, name string, args ...string) (string, error) {
	return shEnv(nil, dir, timeout, name, args...)
}

// shEnv is sh with extra environment variables (NAME=value).
func shEnv(env []string, dir string, timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// gitCommonDir is the shared .git folder of the repo that path belongs to.
func gitCommonDir(path string) (string, error) {
	common, err := sh(path, 10*time.Second, "git", "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(path, common)
	}
	return common, nil
}

// DetectLayout says if path is in a bare-mode repo, a normal clone, or "" when it is not a git repo.
func DetectLayout(path string) string {
	common, err := gitCommonDir(path)
	if err != nil {
		return ""
	}
	if bare, _ := sh(common, 10*time.Second, "git", "rev-parse", "--is-bare-repository"); bare == "true" {
		return LayoutBare
	}
	return LayoutClone
}

// worktreePath is the worktrunk template that puts a worktree next to a bare repo in <project>/.git, as
// <project>/<branch>. Worktrunk's own default there is the hidden folder <project>/.git.<branch>.
const worktreePath = "{{ repo_path }}/../{{ branch | sanitize }}"

// worktreeEnv sets worktreePath for a bare repo that lives in a folder called .git. Other repos keep
// the worktree-path of the user's own worktrunk config.
func worktreeEnv(repo string) []string {
	if common, err := gitCommonDir(repo); err == nil && filepath.Base(common) == ".git" && DetectLayout(repo) == LayoutBare {
		return []string{"WORKTRUNK_WORKTREE_PATH=" + worktreePath}
	}
	return nil
}

// setupScript takes the URL, the folder, the layout, the claude program and "clone" or "" as $1 to $5.
// Clone (bare is the layout the worktrunk docs show: a bare clone in <folder>/.git with the fetch rule
// and default branch set). Then, for a worktrunk repo: wt makes the worktree of the default branch,
// and claude starts in it. No --yes: wt asks before it runs hooks that came with a new clone.
const setupScript = `
fail() { printf '\nSetup failed. Press enter to go back to orch. '; read -r _; exit 1; }
if [ "$5" = clone ]; then
	if [ "$3" = bare ]; then
		git clone --bare -- "$1" "$2/.git" || fail
		(cd "$2" && git config remote.origin.fetch '+refs/heads/*:refs/remotes/origin/*' &&
			git fetch origin && git remote set-head origin --auto) || { rm -rf -- "$2/.git"; fail; }
	else
		git clone -- "$1" "$2" || fail
	fi
fi
if [ "$3" = bare ]; then
	cd "$2" || fail
	common=$(git rev-parse --path-format=absolute --git-common-dir)
	case "$common" in */.git) [ "$(git -C "$common" rev-parse --is-bare-repository)" = true ] &&
		export WORKTRUNK_WORKTREE_PATH='` + worktreePath + `' ;; esac
	branch=$(git symbolic-ref --short -q HEAD || echo '^')
	wt switch "$branch" --no-cd || fail
	[ -z "$4" ] || wt switch "$branch" --no-cd -x "$4"
fi
exit 0`

// SetupCommand makes a repo ready: it clones remote into dir when clone is set. When the layout is bare
// (worktrunk), it also makes the worktree of the default branch with wt, with no agent run, and starts
// claude (the program in claudePath; "" skips it) in that folder, so claude can ask its first questions
// there, like "do you trust this folder". It runs in the user's terminal (tea.ExecProcess), so git and wt
// can show progress and ask questions.
func SetupCommand(remote, dir, layout, claudePath string, clone bool) *exec.Cmd {
	do := ""
	if clone {
		do = "clone"
	}
	return exec.Command("sh", "-c", setupScript, "sh", remote, dir, layout, claudePath, do)
}

// NewWorktree makes a worktree on a new branch and returns its folder.
func NewWorktree(layout, repo, branch string) (string, error) {
	switch layout {
	case LayoutBare:
		// wt may run project hooks (install, copy .env), so it gets a long time.
		if _, err := shEnv(worktreeEnv(repo), repo, 10*time.Minute, "wt", "switch", "--create", branch, "--no-cd", "--yes"); err != nil {
			return "", err
		}
		return worktreeOf(repo, branch)
	case LayoutClone:
		dir := filepath.Join(repo, ".claude", "worktrees", branch)
		_, err := sh(repo, time.Minute, "git", "worktree", "add", "-b", branch, dir)
		return dir, err
	}
	return "", fmt.Errorf("no worktree for layout %q", layout)
}

// worktreeOf finds the folder of the worktree that has branch checked out.
func worktreeOf(repo, branch string) (string, error) {
	out, err := sh(repo, 10*time.Second, "git", "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	dir := ""
	for _, line := range strings.Split(out, "\n") {
		switch k, v, _ := strings.Cut(line, " "); k {
		case "worktree":
			dir = v
		case "branch":
			if v == "refs/heads/"+branch {
				return dir, nil
			}
		}
	}
	return "", fmt.Errorf("git worktree list has no worktree for branch %s", branch)
}

// hash is 4 random hex characters. One run shares one hash.
func hash() string {
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
