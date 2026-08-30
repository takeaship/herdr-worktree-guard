package runner

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

type Runner interface {
	Run(name string, args ...string) ([]byte, error)
	RunEnv(env map[string]string, name string, args ...string) ([]byte, error)
}
type Exec struct{}

func (Exec) Run(name string, args ...string) ([]byte, error) {
	return Exec{}.RunEnv(nil, name, args...)
}

func (Exec) RunEnv(env map[string]string, name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	if len(env) > 0 {
		values := os.Environ()
		for key, value := range env {
			prefix := key + "="
			filtered := values[:0]
			for _, item := range values {
				if !strings.HasPrefix(item, prefix) {
					filtered = append(filtered, item)
				}
			}
			values = append(filtered, prefix+value)
		}
		cmd.Env = values
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}
