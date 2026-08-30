package herdr

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/takeaship/herdr-worktree-guard/internal/runner"
)

type Agent struct {
	Name          string `json:"name"`
	Status        string `json:"agent_status"`
	CWD           string `json:"cwd"`
	ForegroundCWD string `json:"foreground_cwd"`
	WorkspaceID   string `json:"workspace_id"`
	PaneID        string `json:"pane_id"`
	Session       struct {
		Value string `json:"value"`
	} `json:"agent_session"`
	HerdrSession string `json:"herdr_session,omitempty"`
	HerdrSocket  string `json:"herdr_socket,omitempty"`
}
type Workspace struct {
	ID       string `json:"workspace_id"`
	Worktree *struct {
		CheckoutPath string `json:"checkout_path"`
	} `json:"worktree"`
	HerdrSession string `json:"herdr_session,omitempty"`
	HerdrSocket  string `json:"herdr_socket,omitempty"`
}
type Session struct {
	Name       string `json:"name"`
	Running    bool   `json:"running"`
	SocketPath string `json:"socket_path"`
}
type Live struct {
	Agents     []Agent
	Workspaces []Workspace
	Sessions   []Session
	Available  bool
}
type Client struct{ Run runner.Runner }

func (c Client) Sessions() ([]Session, error) {
	data, err := c.Run.Run("herdr", "session", "list", "--json")
	if err != nil {
		return nil, err
	}
	var response struct {
		Sessions *[]Session `json:"sessions"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("decode herdr sessions: %w", err)
	}
	if response.Sessions == nil {
		return nil, errors.New("decode herdr sessions: missing sessions field")
	}
	return *response.Sessions, nil
}

func (c Client) AgentsAt(socket string) ([]Agent, error) {
	data, err := c.Run.RunEnv(map[string]string{"HERDR_SOCKET_PATH": socket}, "herdr", "agent", "list")
	if err != nil {
		return nil, err
	}
	var response struct {
		Result *struct {
			Agents []Agent `json:"agents"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("decode herdr agents: %w", err)
	}
	if response.Result == nil {
		return nil, errors.New("decode herdr agents: missing result field")
	}
	return response.Result.Agents, nil
}
func (c Client) WorkspacesAt(socket string) ([]Workspace, error) {
	data, err := c.Run.RunEnv(map[string]string{"HERDR_SOCKET_PATH": socket}, "herdr", "workspace", "list")
	if err != nil {
		return nil, err
	}
	var response struct {
		Result *struct {
			Workspaces []Workspace `json:"workspaces"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("decode herdr workspaces: %w", err)
	}
	if response.Result == nil {
		return nil, errors.New("decode herdr workspaces: missing result field")
	}
	return response.Result.Workspaces, nil
}

func (c Client) AllLive() Live {
	result := Live{Available: true, Agents: []Agent{}, Workspaces: []Workspace{}}
	sessions, err := c.Sessions()
	if err != nil {
		result.Available = false
		return result
	}
	result.Sessions = sessions
	for _, session := range sessions {
		if !session.Running {
			continue
		}
		if session.SocketPath == "" {
			result.Available = false
			continue
		}
		agents, agentErr := c.AgentsAt(session.SocketPath)
		workspaces, workspaceErr := c.WorkspacesAt(session.SocketPath)
		if agentErr != nil || workspaceErr != nil {
			result.Available = false
			continue
		}
		for i := range agents {
			agents[i].HerdrSession = session.Name
			agents[i].HerdrSocket = session.SocketPath
		}
		for i := range workspaces {
			workspaces[i].HerdrSession = session.Name
			workspaces[i].HerdrSocket = session.SocketPath
		}
		result.Agents = append(result.Agents, agents...)
		result.Workspaces = append(result.Workspaces, workspaces...)
	}
	return result
}

func (c Client) FocusWorkspace(socket, id string) error {
	if socket == "" {
		return errors.New("recorded Herdr socket is missing")
	}
	_, err := c.Run.RunEnv(map[string]string{"HERDR_SOCKET_PATH": socket}, "herdr", "workspace", "focus", id)
	return err
}
func (c Client) FocusAgent(socket, target string) error {
	if socket == "" {
		return errors.New("recorded Herdr socket is missing")
	}
	_, err := c.Run.RunEnv(map[string]string{"HERDR_SOCKET_PATH": socket}, "herdr", "agent", "focus", target)
	return err
}

func SamePath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(aa); err == nil {
		aa = resolved
	}
	if resolved, err := filepath.EvalSymlinks(bb); err == nil {
		bb = resolved
	}
	return filepath.Clean(aa) == filepath.Clean(bb)
}

func CurrentSession(sessions []Session) (Session, bool) {
	socket := os.Getenv("HERDR_SOCKET_PATH")
	if socket == "" {
		return Session{}, false
	}
	for _, session := range sessions {
		if SamePath(session.SocketPath, socket) {
			return session, true
		}
	}
	return Session{}, false
}
