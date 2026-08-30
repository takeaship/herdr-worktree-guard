package herdr

import (
	"encoding/json"
	"fmt"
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
}
type Workspace struct {
	ID       string `json:"workspace_id"`
	Worktree *struct {
		CheckoutPath string `json:"checkout_path"`
	} `json:"worktree"`
}
type Client struct{ Run runner.Runner }

func (c Client) Agents() ([]Agent, error) {
	data, err := c.Run.Run("herdr", "agent", "list")
	if err != nil {
		return nil, err
	}
	var response struct {
		Result struct {
			Agents []Agent `json:"agents"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("decode herdr agents: %w", err)
	}
	return response.Result.Agents, nil
}
func (c Client) Workspaces() ([]Workspace, error) {
	data, err := c.Run.Run("herdr", "workspace", "list")
	if err != nil {
		return nil, err
	}
	var response struct {
		Result struct {
			Workspaces []Workspace `json:"workspaces"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return nil, fmt.Errorf("decode herdr workspaces: %w", err)
	}
	return response.Result.Workspaces, nil
}
func (c Client) FocusWorkspace(id string) error {
	_, err := c.Run.Run("herdr", "workspace", "focus", id)
	return err
}
func (c Client) FocusAgent(target string) error {
	_, err := c.Run.Run("herdr", "agent", "focus", target)
	return err
}

func SamePath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && filepath.Clean(aa) == filepath.Clean(bb)
}
