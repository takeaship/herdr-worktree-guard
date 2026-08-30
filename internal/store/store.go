package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/takeaship/herdr-worktree-guard/internal/model"
)

type Store struct{ Dir string }

func DefaultDir() (string, error) {
	if value := os.Getenv("HERDR_WORKTREE_GUARD_STATE_DIR"); value != "" {
		return value, nil
	}
	if value := os.Getenv("XDG_STATE_HOME"); value != "" {
		return filepath.Join(value, "herdr-worktree-guard"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "herdr-worktree-guard"), nil
}

func (s Store) WithLock(fn func(*model.State) error) error {
	return s.withLock(fn, false)
}

// WithLockSave persists state changes even when fn reports an operational error.
func (s Store) WithLockSave(fn func(*model.State) error) error {
	return s.withLock(fn, true)
}

func (s Store) withLock(fn func(*model.State) error, saveOnError bool) error {
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(s.Dir, "state.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) //nolint:errcheck
	state, err := s.Load()
	if err != nil {
		return err
	}
	operationErr := fn(&state)
	if operationErr != nil && !saveOnError {
		return operationErr
	}
	return errors.Join(operationErr, s.Save(state))
}

func (s Store) Load() (model.State, error) {
	data, err := os.ReadFile(filepath.Join(s.Dir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return model.NewState(), nil
	}
	if err != nil {
		return model.State{}, err
	}
	var state model.State
	if err := json.Unmarshal(data, &state); err != nil {
		return model.State{}, fmt.Errorf("decode state: %w", err)
	}
	if state.Version != model.SchemaVersion {
		return model.State{}, fmt.Errorf("unsupported state version %d", state.Version)
	}
	return state, nil
}

func (s Store) Save(state model.State) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(s.Dir, "state-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(s.Dir, "state.json"))
}
