package store

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/takeaship/herdr-worktree-guard/internal/model"
)

func TestDefaultDirSelection(t *testing.T) {
	t.Setenv("HERDR_WORKTREE_GUARD_STATE_DIR", "/guard")
	t.Setenv("HERDR_PLUGIN_STATE_DIR", "/per-session")
	t.Setenv("XDG_STATE_HOME", "/xdg")
	if got, _ := DefaultDir(); got != "/guard" {
		t.Fatalf("override: %s", got)
	}
	t.Setenv("HERDR_WORKTREE_GUARD_STATE_DIR", "")
	if got, _ := DefaultDir(); got != "/xdg/herdr-worktree-guard" {
		t.Fatalf("XDG selection: %s", got)
	}
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "/home/test")
	if got, _ := DefaultDir(); got != "/home/test/.local/state/herdr-worktree-guard" {
		t.Fatalf("home fallback: %s", got)
	}
}

func TestAtomicPersistenceBasics(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.WithLock(func(state *model.State) error {
		state.Entries = append(state.Entries, model.Entry{Task: "1"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Entries) != 1 || loaded.Entries[0].Task != "1" {
		t.Fatalf("unexpected state: %#v", loaded)
	}
	if matches, _ := filepath.Glob(filepath.Join(s.Dir, "state-*.tmp")); len(matches) != 0 {
		t.Fatalf("temporary files remain: %v", matches)
	}
}

func TestWithLockSavePersistsBeforeReturningOperationError(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	want := errors.New("later operation failed")
	err := s.WithLockSave(func(state *model.State) error {
		state.Tombstones = append(state.Tombstones, model.Tombstone{Entry: model.Entry{Task: "removed"}})
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("missing operation error: %v", err)
	}
	loaded, loadErr := s.Load()
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if len(loaded.Tombstones) != 1 {
		t.Fatalf("mutation was not saved: %#v", loaded)
	}
}
