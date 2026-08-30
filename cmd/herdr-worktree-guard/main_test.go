package main

import (
	"bytes"
	"errors"
	"fmt"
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
	"github.com/takeaship/herdr-worktree-guard/internal/store"
)

type failingSaveStore struct {
	state   model.State
	saveErr error
}

func (s *failingSaveStore) Load() (model.State, error) { return s.state, nil }
func (s *failingSaveStore) WithLock(fn func(*model.State) error) error {
	if err := fn(&s.state); err != nil {
		return err
	}
	return s.saveErr
}
func (s *failingSaveStore) WithLockSave(fn func(*model.State) error) error {
	return errors.Join(fn(&s.state), s.saveErr)
}

type recordingRunner struct{ calls []string }

func (r *recordingRunner) Run(name string, args ...string) ([]byte, error) {
	return r.RunEnv(nil, name, args...)
}
func (r *recordingRunner) RunEnv(_ map[string]string, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	return []byte{}, nil
}

func ownershipAgent(path, pane, workspace, sessionName, socket, agentSession string) herdr.Agent {
	a := herdr.Agent{CWD: path, PaneID: pane, WorkspaceID: workspace, HerdrSession: sessionName, HerdrSocket: socket}
	a.Session.Value = agentSession
	return a
}
func ownershipWorkspace(path, id, sessionName, socket string) herdr.Workspace {
	return herdr.Workspace{ID: id, HerdrSession: sessionName, HerdrSocket: socket, Worktree: &struct {
		CheckoutPath string `json:"checkout_path"`
	}{CheckoutPath: path}}
}

func TestCaptureOwnership(t *testing.T) {
	path := t.TempDir()
	tests := []struct {
		name                                                        string
		live                                                        herdr.Live
		pane, socket                                                string
		wantWorkspace, wantPane, wantSession, wantSocket, wantAgent string
	}{
		{name: "unrelated caller", live: herdr.Live{Available: true, Agents: []herdr.Agent{ownershipAgent(t.TempDir(), "caller-pane", "caller-workspace", "default", "/socket/caller", "caller-agent")}}, pane: "caller-pane", socket: "/socket/caller"},
		{name: "outside Herdr unique agent", live: herdr.Live{Available: true, Agents: []herdr.Agent{ownershipAgent(path, "w2:p1", "w2", "other", "/socket/other", "agent-2")}}, wantWorkspace: "w2", wantPane: "w2:p1", wantSession: "other", wantSocket: "/socket/other", wantAgent: "agent-2"},
		{name: "unique workspace", live: herdr.Live{Available: true, Workspaces: []herdr.Workspace{ownershipWorkspace(path, "w3", "third", "/socket/third")}}, wantWorkspace: "w3", wantSession: "third", wantSocket: "/socket/third"},
		{name: "ambiguous cross-session", live: herdr.Live{Available: true, Agents: []herdr.Agent{ownershipAgent(path, "w1:p1", "w1", "one", "/socket/one", "a1"), ownershipAgent(path, "w1:p1", "w1", "two", "/socket/two", "a2")}}},
		{name: "current pane disambiguates", live: herdr.Live{Available: true, Agents: []herdr.Agent{ownershipAgent(path, "w1:p1", "w1", "one", "/socket/one", "a1"), ownershipAgent(path, "w1:p1", "w1", "two", "/socket/two", "a2")}}, pane: "w1:p1", socket: "/socket/two", wantWorkspace: "w1", wantPane: "w1:p1", wantSession: "two", wantSocket: "/socket/two", wantAgent: "a2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := model.Entry{Worktree: path, WorkspaceID: "caller-workspace", PaneID: "caller-pane", HerdrSession: "caller", HerdrSocket: "/socket/caller"}
			captureOwnership(&entry, tt.live, tt.pane, tt.socket)
			if entry.WorkspaceID != tt.wantWorkspace || entry.PaneID != tt.wantPane || entry.HerdrSession != tt.wantSession || entry.HerdrSocket != tt.wantSocket || entry.AgentSession != tt.wantAgent {
				t.Fatalf("unexpected ownership: %#v", entry)
			}
		})
	}
}

type brokenSessionRunner struct{}

func (brokenSessionRunner) Run(name string, args ...string) ([]byte, error) {
	return brokenSessionRunner{}.RunEnv(nil, name, args...)
}
func (brokenSessionRunner) RunEnv(_ map[string]string, _ string, args ...string) ([]byte, error) {
	switch strings.Join(args, " ") {
	case "session list --json":
		return []byte(`{"sessions":[{"name":"broken","running":true,"socket_path":"/socket/broken"}]}`), nil
	case "workspace list":
		return []byte(`{"result":{"workspaces":[]}}`), nil
	default:
		return nil, errors.New("session socket unavailable")
	}
}
func TestDoctorFailsForUnqueryableRunningSession(t *testing.T) {
	s := store.Store{Dir: t.TempDir()}
	out := &bytes.Buffer{}
	a := app{out: out, err: &bytes.Buffer{}, store: s, storeDir: s.Dir, herdr: herdr.Client{Run: brokenSessionRunner{}}, now: time.Now}
	if err := a.doctor(nil); err == nil {
		t.Fatal("doctor accepted broken running session")
	}
	if !strings.Contains(out.String(), "Herdr sessions: ERROR") {
		t.Fatalf("missing diagnosis: %s", out.String())
	}
}

func TestTrackUnlocksWhenStateSaveFails(t *testing.T) {
	r := &recordingRunner{}
	saveErr := errors.New("state save failed")
	s := &failingSaveStore{state: model.NewState(), saveErr: saveErr}
	a := app{out: &bytes.Buffer{}, err: &bytes.Buffer{}, store: s, git: gitx.Client{Run: r}, now: time.Now}
	entry := model.Entry{Task: "42", Worktree: "/tmp/wt"}
	err := a.persistEntry(entry.Worktree, entry)
	if !errors.Is(err, saveErr) {
		t.Fatalf("missing save failure: %v", err)
	}
	joined := strings.Join(r.calls, "\n")
	if !strings.Contains(joined, "worktree lock") || !strings.Contains(joined, "worktree unlock") {
		t.Fatalf("lock was not rolled back: %s", joined)
	}
}

type hybridRunner struct{ failRemove string }

func (r hybridRunner) Run(name string, args ...string) ([]byte, error) {
	return r.RunEnv(nil, name, args...)
}
func (r hybridRunner) RunEnv(env map[string]string, name string, args ...string) ([]byte, error) {
	if name == "herdr" {
		if strings.Join(args, " ") == "session list --json" {
			return []byte(`{"sessions":[]}`), nil
		}
		return nil, fmt.Errorf("unexpected herdr call %v", args)
	}
	if name == "git" && len(args) >= 5 && args[2] == "worktree" && args[3] == "remove" && args[4] == r.failRemove {
		return nil, errors.New("injected remove failure")
	}
	return runner.Exec{}.RunEnv(env, name, args...)
}
func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
func makeRepoWithWorktrees(t *testing.T) (string, string, string, string) {
	t.Helper()
	root := t.TempDir()
	gitRun(t, root, "init", "-b", "main")
	gitRun(t, root, "config", "user.email", "test@example.com")
	gitRun(t, root, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(root, "README"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", "README")
	gitRun(t, root, "commit", "-m", "initial")
	a := filepath.Join(t.TempDir(), "a")
	b := filepath.Join(t.TempDir(), "b")
	gitRun(t, root, "worktree", "add", "-b", "a", a)
	gitRun(t, a, "commit", "--allow-empty", "-m", "a")
	gitRun(t, root, "merge", "--ff-only", "a")
	gitRun(t, root, "worktree", "add", "-b", "b", b)
	gitRun(t, b, "commit", "--allow-empty", "-m", "b")
	gitRun(t, root, "merge", "--ff-only", "b")
	gitRun(t, root, "worktree", "lock", "--reason", "herdr-worktree-guard task=a", a)
	gitRun(t, root, "worktree", "lock", "--reason", "herdr-worktree-guard task=b", b)
	return root, a, b, gitRun(t, b, "rev-parse", "HEAD")
}

func TestGCBatchPersistsEarlierRemovalAndUsesCurrentHead(t *testing.T) {
	root, wa, wb, currentHead := makeRepoWithWorktrees(t)
	done := time.Now().Add(-400 * time.Hour)
	state := model.NewState()
	state.Entries = []model.Entry{{Task: "a", RepoRoot: root, Worktree: wa, Head: "recorded-before-work", Base: "main", DoneAt: &done}, {Task: "b", RepoRoot: root, Worktree: wb, Head: currentHead, Base: "main", DoneAt: &done}}
	s := store.Store{Dir: t.TempDir()}
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	r := hybridRunner{failRemove: wb}
	out := &bytes.Buffer{}
	a := app{out: out, err: &bytes.Buffer{}, store: s, storeDir: s.Dir, git: gitx.Client{Run: r}, herdr: herdr.Client{Run: r}, now: time.Now}
	err := a.gc([]string{"--apply", "--older-than", "336h"})
	if err == nil || !strings.Contains(err.Error(), "injected remove failure") {
		t.Fatalf("expected batch error: %v", err)
	}
	saved, loadErr := s.Load()
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if len(saved.Tombstones) != 1 || saved.Tombstones[0].Entry.Task != "a" {
		t.Fatalf("earlier tombstone not persisted: %#v", saved)
	}
	if len(saved.Entries) != 1 || saved.Entries[0].Task != "b" {
		t.Fatalf("failed entry not retained: %#v", saved)
	}
	if _, statErr := os.Stat(wa); !os.IsNotExist(statErr) {
		t.Fatalf("first worktree was not removed: %v", statErr)
	}
}

func TestPluginManifestAndOpenScriptCompatibility(t *testing.T) {
	manifest, err := os.ReadFile(filepath.Join("..", "..", "herdr-plugin.toml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(manifest)
	for _, want := range []string{`placement = "overlay"`, `command = ["./scripts/open-guard.sh"]`, `command = ["./bin/herdr-worktree-guard", "tui"]`} {
		if !strings.Contains(text, want) {
			t.Errorf("manifest missing %s", want)
		}
	}
	if strings.Contains(text, "sh\", \"-c") || strings.Contains(text, `placement = "popup"`) {
		t.Fatal("manifest uses incompatible shell or popup configuration")
	}
	script, err := os.ReadFile(filepath.Join("..", "..", "scripts", "open-guard.sh"))
	if err != nil {
		t.Fatal(err)
	}
	open := string(script)
	if !strings.Contains(open, "HERDR_BIN_PATH") || strings.Contains(open, "--workspace") || strings.Contains(open, "--width") || strings.Contains(open, "--height") {
		t.Fatalf("incompatible open script: %s", open)
	}
}

func TestBuildInstallerOwnershipMarker(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	installDir := t.TempDir()
	cmd := exec.Command("bash", filepath.Join(root, "scripts", "build.sh"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "HERDR_WORKTREE_GUARD_CLI_INSTALL_DIR="+installDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("first install: %v: %s", err, out)
	}
	target := filepath.Join(installDir, "herdr-worktree-guard")
	if _, err := os.Stat(target + ".sha256"); err != nil {
		t.Fatal("checksum marker missing")
	}
	if err := os.WriteFile(target, []byte("unrelated"), 0755); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("bash", filepath.Join(root, "scripts", "build.sh"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "HERDR_WORKTREE_GUARD_CLI_INSTALL_DIR="+installDir)
	if err := cmd.Run(); err == nil {
		t.Fatal("installer overwrote a modified target")
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "unrelated" {
		t.Fatal("modified target was changed")
	}
}

func TestTombstoneKeepsRepositoryInOrphanDiscovery(t *testing.T) {
	root, wa, _, _ := makeRepoWithWorktrees(t)
	state := model.NewState()
	state.Tombstones = []model.Tombstone{{Entry: model.Entry{Task: "old", RepoRoot: root, Worktree: wa}}}
	r := hybridRunner{}
	a := app{out: &bytes.Buffer{}, err: &bytes.Buffer{}, git: gitx.Client{Run: r}, herdr: herdr.Client{Run: r}, now: time.Now}
	report := a.reconcile(state, 336*time.Hour)
	if len(report.Orphans) != 2 {
		t.Fatalf("expected tombstone repo worktrees as orphans, got %#v", report.Orphans)
	}
}

func TestTrackStoresPrimaryCheckoutAsRepoRoot(t *testing.T) {
	root, worktree, _, _ := makeRepoWithWorktrees(t)
	gitRun(t, root, "worktree", "unlock", worktree)
	s := store.Store{Dir: t.TempDir()}
	r := hybridRunner{}
	a := app{out: &bytes.Buffer{}, err: &bytes.Buffer{}, store: s, storeDir: s.Dir, git: gitx.Client{Run: r}, herdr: herdr.Client{Run: r}, now: time.Now}
	if err := a.track([]string{"--task", "tracked", "--summary", "test", "--worktree", worktree, "--base", "main"}); err != nil {
		t.Fatal(err)
	}
	state, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Entries) != 1 || !herdr.SamePath(state.Entries[0].RepoRoot, root) || herdr.SamePath(state.Entries[0].RepoRoot, worktree) {
		t.Fatalf("wrong repository root: %#v", state.Entries)
	}
}
