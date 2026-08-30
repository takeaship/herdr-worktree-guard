package guard

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/takeaship/herdr-worktree-guard/internal/gitx"
	"github.com/takeaship/herdr-worktree-guard/internal/herdr"
	"github.com/takeaship/herdr-worktree-guard/internal/model"
	"github.com/takeaship/herdr-worktree-guard/internal/runner"
)

func eligibleFixture() (model.Entry, []gitx.Worktree, Live, time.Time) {
	now := time.Now()
	done := now.Add(-48 * time.Hour)
	e := model.Entry{Task: "42", RepoRoot: "/repo", Worktree: "/repo/.wt/x", Head: "abc", Base: "main", DoneAt: &done}
	w := []gitx.Worktree{{Path: "/repo", Branch: "main"}, {Path: e.Worktree, Branch: "x", LockReason: ExpectedLock(e.Task)}}
	return e, w, Live{Available: true}, now
}
func TestEvaluateEveryRefusalCondition(t *testing.T) {
	e, w, l, now := eligibleFixture()
	base := Evaluate(e, w, l, now, 24*time.Hour, true, true, true)
	if !base.Eligible() {
		t.Fatalf("fixture not eligible: %v", base.Reasons)
	}
	tests := []struct {
		name   string
		mutate func(*model.Entry, *[]gitx.Worktree, *Live, *bool, *bool, *bool)
	}{
		{"not done", func(e *model.Entry, _ *[]gitx.Worktree, _ *Live, _ *bool, _ *bool, _ *bool) { e.DoneAt = nil }},
		{"not aged", func(e *model.Entry, _ *[]gitx.Worktree, _ *Live, _ *bool, _ *bool, _ *bool) { x := now; e.DoneAt = &x }},
		{"missing", func(_ *model.Entry, w *[]gitx.Worktree, _ *Live, _ *bool, _ *bool, _ *bool) { *w = (*w)[:1] }},
		{"primary", func(e *model.Entry, _ *[]gitx.Worktree, _ *Live, _ *bool, _ *bool, _ *bool) { e.Worktree = "/repo" }},
		{"dirty", func(_ *model.Entry, _ *[]gitx.Worktree, _ *Live, c *bool, _ *bool, _ *bool) { *c = false }},
		{"unmerged", func(_ *model.Entry, _ *[]gitx.Worktree, _ *Live, _ *bool, m *bool, _ *bool) { *m = false }},
		{"workspace", func(e *model.Entry, _ *[]gitx.Worktree, l *Live, _ *bool, _ *bool, _ *bool) {
			e.WorkspaceID = "w1"
			e.HerdrSocket = "/socket/a"
			l.Workspaces = append(l.Workspaces, herdr.Workspace{ID: "w1", HerdrSocket: "/socket/a"})
		}},
		{"agent", func(e *model.Entry, _ *[]gitx.Worktree, l *Live, _ *bool, _ *bool, _ *bool) {
			l.Agents = append(l.Agents, herdr.Agent{CWD: e.Worktree})
		}},
		{"herdr unknown", func(_ *model.Entry, _ *[]gitx.Worktree, l *Live, _ *bool, _ *bool, _ *bool) { l.Available = false }},
		{"wrong lock", func(_ *model.Entry, w *[]gitx.Worktree, _ *Live, _ *bool, _ *bool, _ *bool) {
			(*w)[1].LockReason = "someone else"
		}},
		{"git unknown", func(_ *model.Entry, _ *[]gitx.Worktree, _ *Live, _ *bool, _ *bool, k *bool) { *k = false }},
		{"malformed", func(e *model.Entry, _ *[]gitx.Worktree, _ *Live, _ *bool, _ *bool, _ *bool) { e.Base = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, w, l, now := eligibleFixture()
			clean, merged, known := true, true, true
			tt.mutate(&e, &w, &l, &clean, &merged, &known)
			s := Evaluate(e, w, l, now, 24*time.Hour, clean, merged, known)
			if s.Eligible() {
				t.Fatal("expected refusal")
			}
		})
	}
}

func TestEvaluateBlocksReopenedWorkspaceAndAnotherSessionAgent(t *testing.T) {
	e, w, live, now := eligibleFixture()
	checkout := e.Worktree
	live.Workspaces = []herdr.Workspace{{ID: "new-id", HerdrSession: "other", HerdrSocket: "/socket/other", Worktree: &struct {
		CheckoutPath string `json:"checkout_path"`
	}{CheckoutPath: checkout}}}
	if status := Evaluate(e, w, live, now, 24*time.Hour, true, true, true); !status.LiveWorkspace || status.Eligible() {
		t.Fatalf("reopened workspace was not blocked: %#v", status)
	}
	live.Workspaces = nil
	live.Agents = []herdr.Agent{{CWD: e.Worktree, HerdrSession: "other", HerdrSocket: "/socket/other"}}
	if status := Evaluate(e, w, live, now, 24*time.Hour, true, true, true); !status.LiveAgent || status.Eligible() {
		t.Fatalf("other-session agent was not blocked: %#v", status)
	}
}

func TestSamePathResolvesSymlinks(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if !same(dir, link) {
		t.Fatal("symlink paths should match")
	}
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
func TestAllowedCleanupWithTemporaryRepository(t *testing.T) {
	root := t.TempDir()
	run(t, root, "init", "-b", "main")
	run(t, root, "config", "user.email", "test@example.com")
	run(t, root, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(root, "README"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	run(t, root, "add", "README")
	run(t, root, "commit", "-m", "initial")
	wt := filepath.Join(t.TempDir(), "feature")
	run(t, root, "worktree", "add", "-b", "feature", wt)
	run(t, wt, "commit", "--allow-empty", "-m", "feature")
	run(t, root, "merge", "--ff-only", "feature")
	reason := ExpectedLock("42")
	run(t, root, "worktree", "lock", "--reason", reason, wt)
	g := gitx.Client{Run: runner.Exec{}}
	wts, err := g.Worktrees(root)
	if err != nil {
		t.Fatal(err)
	}
	clean, err := g.Clean(wt)
	if err != nil {
		t.Fatal(err)
	}
	head := run(t, wt, "rev-parse", "HEAD")
	merged, err := g.Merged(root, head, "main")
	if err != nil {
		t.Fatal(err)
	}
	done := time.Now().Add(-48 * time.Hour)
	e := model.Entry{Task: "42", RepoRoot: root, Worktree: wt, Head: head, Base: "main", DoneAt: &done}
	status := Evaluate(e, wts, Live{Available: true}, time.Now(), 24*time.Hour, clean, merged, true)
	if !status.Eligible() {
		t.Fatalf("expected eligible: %v", status.Reasons)
	}
	if err := g.Unlock(wt); err != nil {
		t.Fatal(err)
	}
	if err := g.Remove(root, wt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree still present: %v", err)
	}
}
