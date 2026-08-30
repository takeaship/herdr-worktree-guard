package guard

import (
	"fmt"
	"sort"
	"time"

	"github.com/takeaship/herdr-worktree-guard/internal/gitx"
	"github.com/takeaship/herdr-worktree-guard/internal/herdr"
	"github.com/takeaship/herdr-worktree-guard/internal/model"
)

const LockPrefix = "herdr-worktree-guard task="

type Live = herdr.Live
type Status struct {
	Entry                                                               model.Entry `json:"entry"`
	Present, Linked, Clean, Merged, LiveWorkspace, LiveAgent, OwnedLock bool
	Herdr                                                               string   `json:"herdr"`
	Reasons                                                             []string `json:"reasons,omitempty"`
}
type Orphan struct{ RepoRoot, Worktree, Branch string }

func ExpectedLock(task string) string { return LockPrefix + task }

func Evaluate(entry model.Entry, worktrees []gitx.Worktree, live Live, now time.Time, olderThan time.Duration, clean, merged bool, gitKnown bool) Status {
	s := Status{Entry: entry, Clean: clean, Merged: merged, Herdr: "unknown"}
	var found *gitx.Worktree
	for i := range worktrees {
		if same(worktrees[i].Path, entry.Worktree) {
			found = &worktrees[i]
			break
		}
	}
	if found != nil {
		s.Present = true
		s.Linked = len(worktrees) > 0 && !same(worktrees[0].Path, entry.Worktree)
		s.OwnedLock = found.LockReason == ExpectedLock(entry.Task)
	}
	if live.Available {
		s.Herdr = "inactive"
		for _, w := range live.Workspaces {
			recordedID := w.ID == entry.WorkspaceID && entry.WorkspaceID != "" && sameSession(entry.HerdrSession, entry.HerdrSocket, w.HerdrSession, w.HerdrSocket)
			if recordedID || (w.Worktree != nil && herdr.SamePath(w.Worktree.CheckoutPath, entry.Worktree)) {
				s.LiveWorkspace = true
				s.Herdr = "live"
			}
		}
		for _, a := range live.Agents {
			recordedAgent := entry.AgentSession != "" && a.Session.Value == entry.AgentSession && sameSession(entry.HerdrSession, entry.HerdrSocket, a.HerdrSession, a.HerdrSocket)
			if recordedAgent || herdr.SamePath(a.CWD, entry.Worktree) || herdr.SamePath(a.ForegroundCWD, entry.Worktree) {
				s.LiveAgent = true
				s.Herdr = "live"
			}
		}
	}
	if entry.Task == "" || entry.Worktree == "" || entry.RepoRoot == "" || entry.Base == "" || entry.Head == "" {
		s.Reasons = append(s.Reasons, "malformed tracked entry")
	}
	if entry.DoneAt == nil {
		s.Reasons = append(s.Reasons, "task is not done")
	} else if now.Sub(*entry.DoneAt) < olderThan {
		s.Reasons = append(s.Reasons, "task has not aged long enough")
	}
	if !gitKnown {
		s.Reasons = append(s.Reasons, "git state is unknown")
	}
	if !s.Present {
		s.Reasons = append(s.Reasons, "worktree is not present")
	}
	if !s.Linked {
		s.Reasons = append(s.Reasons, "worktree is not a linked worktree")
	}
	if !s.Clean {
		s.Reasons = append(s.Reasons, "worktree is dirty or cleanliness is unknown")
	}
	if !s.Merged {
		s.Reasons = append(s.Reasons, "HEAD is not merged into recorded base or ancestry is unknown")
	}
	if s.LiveWorkspace {
		s.Reasons = append(s.Reasons, "recorded Herdr workspace is live")
	}
	if s.LiveAgent {
		s.Reasons = append(s.Reasons, "Herdr agent is live in the worktree")
	}
	if !live.Available {
		s.Reasons = append(s.Reasons, "Herdr state is unavailable")
	}
	if !s.OwnedLock {
		s.Reasons = append(s.Reasons, "exact guard-owned lock is missing")
	}
	return s
}
func (s Status) Eligible() bool { return len(s.Reasons) == 0 }
func same(a, b string) bool {
	return herdr.SamePath(a, b)
}
func sameSession(entryName, entrySocket, liveName, liveSocket string) bool {
	if entrySocket != "" {
		return herdr.SamePath(entrySocket, liveSocket)
	}
	return entryName != "" && entryName == liveName
}

func FindOrphans(entries []model.Entry, repo string, worktrees []gitx.Worktree) []Orphan {
	var result []Orphan
	for i, wt := range worktrees {
		if i == 0 {
			continue
		}
		tracked := false
		for _, e := range entries {
			if same(e.Worktree, wt.Path) {
				tracked = true
				break
			}
		}
		if !tracked {
			result = append(result, Orphan{repo, wt.Path, wt.Branch})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Worktree < result[j].Worktree })
	return result
}

func ValidateUnique(entries []model.Entry) error {
	seen := map[string]bool{}
	for _, e := range entries {
		if seen[e.Task] {
			return fmt.Errorf("duplicate task %q", e.Task)
		}
		seen[e.Task] = true
	}
	return nil
}
