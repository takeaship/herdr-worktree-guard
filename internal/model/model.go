package model

import "time"

const SchemaVersion = 1

type State struct {
	Version    int         `json:"version"`
	Entries    []Entry     `json:"entries"`
	Tombstones []Tombstone `json:"tombstones,omitempty"`
}

type Entry struct {
	Task         string     `json:"task"`
	Summary      string     `json:"summary"`
	RepoRoot     string     `json:"repo_root"`
	CommonDir    string     `json:"common_dir"`
	Worktree     string     `json:"worktree"`
	Branch       string     `json:"branch"`
	Head         string     `json:"head"`
	Base         string     `json:"base"`
	WorkspaceID  string     `json:"workspace_id,omitempty"`
	PaneID       string     `json:"pane_id,omitempty"`
	AgentSession string     `json:"agent_session,omitempty"`
	HerdrSession string     `json:"herdr_session,omitempty"`
	HerdrSocket  string     `json:"herdr_socket,omitempty"`
	TrackedAt    time.Time  `json:"tracked_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	DoneAt       *time.Time `json:"done_at,omitempty"`
}

type Tombstone struct {
	Entry     Entry     `json:"entry"`
	RemovedAt time.Time `json:"removed_at"`
}

func NewState() State { return State{Version: SchemaVersion, Entries: []Entry{}} }
