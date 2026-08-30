package gitx

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/takeaship/herdr-worktree-guard/internal/runner"
)

type Worktree struct {
	Path, Head, Branch, LockReason string
	Bare, Detached, Prunable       bool
}

func ParseWorktrees(data []byte) ([]Worktree, error) {
	blocks := strings.Split(strings.TrimSpace(string(data)), "\n\n")
	if len(blocks) == 1 && blocks[0] == "" {
		return nil, nil
	}
	result := make([]Worktree, 0, len(blocks))
	for _, block := range blocks {
		var wt Worktree
		for _, line := range strings.Split(block, "\n") {
			key, value, _ := strings.Cut(line, " ")
			switch key {
			case "worktree":
				wt.Path = value
			case "HEAD":
				wt.Head = value
			case "branch":
				wt.Branch = strings.TrimPrefix(value, "refs/heads/")
			case "locked":
				wt.LockReason = value
			case "bare":
				wt.Bare = true
			case "detached":
				wt.Detached = true
			case "prunable":
				wt.Prunable = true
			}
		}
		if wt.Path == "" {
			return nil, fmt.Errorf("malformed worktree record without path")
		}
		abs, err := filepath.Abs(wt.Path)
		if err != nil {
			return nil, err
		}
		wt.Path = filepath.Clean(abs)
		result = append(result, wt)
	}
	return result, nil
}

type Client struct{ Run runner.Runner }

func (c Client) runAt(path string, args ...string) ([]byte, error) {
	return c.Run.Run("git", append([]string{"-C", path}, args...)...)
}
func trim(data []byte, err error) (string, error) { return strings.TrimSpace(string(data)), err }
func (c Client) RepoRoot(path string) (string, error) {
	return trim(c.runAt(path, "rev-parse", "--show-toplevel"))
}
func (c Client) CommonDir(path string) (string, error) {
	return trim(c.runAt(path, "rev-parse", "--path-format=absolute", "--git-common-dir"))
}
func (c Client) Branch(path string) (string, error) {
	return trim(c.runAt(path, "symbolic-ref", "--quiet", "--short", "HEAD"))
}
func (c Client) Head(path string) (string, error) { return trim(c.runAt(path, "rev-parse", "HEAD")) }
func (c Client) Verify(path, ref string) error {
	_, err := c.runAt(path, "rev-parse", "--verify", ref+"^{commit}")
	return err
}
func (c Client) Worktrees(path string) ([]Worktree, error) {
	data, err := c.runAt(path, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	return ParseWorktrees(data)
}
func (c Client) Clean(path string) (bool, error) {
	data, err := c.runAt(path, "status", "--porcelain=v1", "--untracked-files=all")
	return len(data) == 0, err
}
func (c Client) Merged(path, head, base string) (bool, error) {
	_, err := c.runAt(path, "merge-base", "--is-ancestor", head, base)
	if err == nil {
		return true, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}
func (c Client) Lock(path, reason string) error {
	_, err := c.runAt(path, "worktree", "lock", "--reason", reason, path)
	return err
}
func (c Client) Unlock(path string) error {
	_, err := c.runAt(path, "worktree", "unlock", path)
	return err
}
func (c Client) Remove(repo, path string) error {
	_, err := c.runAt(repo, "worktree", "remove", path)
	return err
}
