package herdr

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRunner struct {
	responses map[string][]byte
	failures  map[string]error
}

func key(env map[string]string, name string, args ...string) string {
	return env["HERDR_SOCKET_PATH"] + "|" + name + " " + strings.Join(args, " ")
}
func (f fakeRunner) Run(name string, args ...string) ([]byte, error) {
	return f.RunEnv(nil, name, args...)
}
func (f fakeRunner) RunEnv(env map[string]string, name string, args ...string) ([]byte, error) {
	k := key(env, name, args...)
	if err := f.failures[k]; err != nil {
		return nil, err
	}
	data, ok := f.responses[k]
	if !ok {
		return nil, fmt.Errorf("unexpected call %s", k)
	}
	return data, nil
}

func TestAllLiveAggregatesRunningSessions(t *testing.T) {
	r := fakeRunner{responses: map[string][]byte{
		"|herdr session list --json": []byte(`{"sessions":[{"name":"default","running":true,"socket_path":"/s/a"},{"name":"other","running":true,"socket_path":"/s/b"},{"name":"stopped","running":false,"socket_path":"/s/c"}]}`),
		"/s/a|herdr agent list":      []byte(`{"result":{"agents":[{"cwd":"/a","pane_id":"w1:p1"}]}}`),
		"/s/a|herdr workspace list":  []byte(`{"result":{"workspaces":[{"workspace_id":"w1"}]}}`),
		"/s/b|herdr agent list":      []byte(`{"result":{"agents":[{"cwd":"/b","pane_id":"w1:p1"}]}}`),
		"/s/b|herdr workspace list":  []byte(`{"result":{"workspaces":[{"workspace_id":"w1"}]}}`),
	}, failures: map[string]error{}}
	live := Client{Run: r}.AllLive()
	if !live.Available || len(live.Agents) != 2 || len(live.Workspaces) != 2 {
		t.Fatalf("unexpected aggregation: %#v", live)
	}
	if live.Agents[1].HerdrSession != "other" || live.Agents[1].HerdrSocket != "/s/b" {
		t.Fatalf("missing session tags: %#v", live.Agents[1])
	}
}

func TestAllLivePartialFailureIsUnavailable(t *testing.T) {
	r := fakeRunner{responses: map[string][]byte{
		"|herdr session list --json": []byte(`{"sessions":[{"name":"a","running":true,"socket_path":"/s/a"},{"name":"b","running":true,"socket_path":"/s/b"}]}`),
		"/s/a|herdr agent list":      []byte(`{"result":{"agents":[]}}`), "/s/a|herdr workspace list": []byte(`{"result":{"workspaces":[]}}`),
		"/s/b|herdr workspace list": []byte(`{"result":{"workspaces":[]}}`),
	}, failures: map[string]error{"/s/b|herdr agent list": errors.New("socket unavailable")}}
	if live := (Client{Run: r}).AllLive(); live.Available {
		t.Fatalf("partial result must be unavailable: %#v", live)
	}
}

func TestSamePathCanonicalizesExistingSymlink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "repo")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if !SamePath(real, link) {
		t.Fatal("expected canonical paths to match")
	}
}
