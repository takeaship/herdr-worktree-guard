package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/takeaship/herdr-worktree-guard/internal/gitx"
	"github.com/takeaship/herdr-worktree-guard/internal/guard"
	"github.com/takeaship/herdr-worktree-guard/internal/herdr"
	"github.com/takeaship/herdr-worktree-guard/internal/model"
	"github.com/takeaship/herdr-worktree-guard/internal/runner"
	"github.com/takeaship/herdr-worktree-guard/internal/store"
)

const version = "0.1.0"

type usageError struct{ message string }

func (e usageError) Error() string { return e.message }

type app struct {
	out, err io.Writer
	store    stateStore
	storeDir string
	git      gitx.Client
	herdr    herdr.Client
	now      func() time.Time
}

type stateStore interface {
	Load() (model.State, error)
	WithLock(func(*model.State) error) error
	WithLockSave(func(*model.State) error) error
}

func main() {
	dir, err := store.DefaultDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	r := runner.Exec{}
	a := app{os.Stdout, os.Stderr, store.Store{Dir: dir}, dir, gitx.Client{Run: r}, herdr.Client{Run: r}, time.Now}
	if err := a.run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		var usage usageError
		if errors.As(err, &usage) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func usage() string {
	return `usage: herdr-worktree-guard <command> [options]

commands: track, list, inspect, focus, done, gc, doctor, tui`
}
func (a app) run(args []string) error {
	if len(args) == 0 {
		return usageError{usage()}
	}
	switch args[0] {
	case "track":
		return a.track(args[1:])
	case "list", "inspect":
		return a.list(args[1:])
	case "focus":
		return a.focus(args[1:])
	case "done":
		return a.done(args[1:])
	case "gc":
		return a.gc(args[1:])
	case "doctor":
		return a.doctor(args[1:])
	case "tui":
		return a.tui(args[1:])
	case "version", "--version", "-v":
		fmt.Fprintln(a.out, version)
		return nil
	default:
		return usageError{fmt.Sprintf("unknown command %q\n%s", args[0], usage())}
	}
}

func flags(name string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	return f
}
func absolute(path string) (string, error) {
	p, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}
func (a app) track(args []string) error {
	f := flags("track")
	task := f.String("task", "", "task identifier")
	summary := f.String("summary", "", "task summary")
	wt := f.String("worktree", "", "linked worktree")
	base := f.String("base", "", "merge target")
	if err := f.Parse(args); err != nil {
		return usageError{err.Error()}
	}
	if *task == "" || *summary == "" {
		return usageError{"track requires --task and --summary"}
	}
	if *wt == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		*wt = cwd
	}
	path, err := absolute(*wt)
	if err != nil {
		return err
	}
	repo, err := a.git.RepoRoot(path)
	if err != nil {
		return err
	}
	repo, _ = absolute(repo)
	common, err := a.git.CommonDir(path)
	if err != nil {
		return err
	}
	wts, err := a.git.Worktrees(repo)
	if err != nil {
		return err
	}
	if len(wts) == 0 {
		return errors.New("repository has no worktree records")
	}
	repo = wts[0].Path
	if filepath.Clean(wts[0].Path) == filepath.Clean(path) {
		return errors.New("refusing to track the primary checkout")
	}
	linked := false
	for _, candidate := range wts {
		if filepath.Clean(candidate.Path) == filepath.Clean(path) {
			linked = true
			break
		}
	}
	if !linked {
		return errors.New("path is not a registered linked worktree")
	}
	branch, err := a.git.Branch(path)
	if err != nil {
		return fmt.Errorf("detached worktrees cannot be tracked: %w", err)
	}
	head, err := a.git.Head(path)
	if err != nil {
		return err
	}
	if *base == "" {
		for _, candidate := range []string{"origin/main", "main", "origin/master", "master"} {
			if a.git.Verify(path, candidate) == nil {
				*base = candidate
				break
			}
		}
	}
	if *base == "" {
		return errors.New("cannot determine base; pass --base REF")
	}
	if err := a.git.Verify(path, *base); err != nil {
		return fmt.Errorf("invalid base %q: %w", *base, err)
	}
	now := a.now().UTC()
	entry := model.Entry{Task: *task, Summary: *summary, RepoRoot: repo, CommonDir: common, Worktree: path, Branch: branch, Head: head, Base: *base, TrackedAt: now, UpdatedAt: now}
	live := a.herdr.AllLive()
	captureOwnership(&entry, live, os.Getenv("HERDR_PANE_ID"), os.Getenv("HERDR_SOCKET_PATH"))
	return a.persistEntry(path, entry)
}

func captureOwnership(entry *model.Entry, live herdr.Live, currentPane, currentSocket string) {
	entry.WorkspaceID = ""
	entry.PaneID = ""
	entry.AgentSession = ""
	entry.HerdrSession = ""
	entry.HerdrSocket = ""
	if !live.Available {
		return
	}
	var agents []herdr.Agent
	for _, agent := range live.Agents {
		if !herdr.SamePath(agent.CWD, entry.Worktree) && !herdr.SamePath(agent.ForegroundCWD, entry.Worktree) {
			continue
		}
		agents = append(agents, agent)
		if currentPane != "" && currentSocket != "" && agent.PaneID == currentPane && herdr.SamePath(agent.HerdrSocket, currentSocket) {
			copyAgentOwnership(entry, agent)
			return
		}
	}
	if len(agents) == 1 {
		copyAgentOwnership(entry, agents[0])
		return
	}
	if len(agents) > 1 {
		return
	}
	var workspaces []herdr.Workspace
	for _, workspace := range live.Workspaces {
		if workspace.Worktree != nil && herdr.SamePath(workspace.Worktree.CheckoutPath, entry.Worktree) {
			workspaces = append(workspaces, workspace)
		}
	}
	if len(workspaces) == 1 {
		entry.WorkspaceID = workspaces[0].ID
		entry.HerdrSession = workspaces[0].HerdrSession
		entry.HerdrSocket = workspaces[0].HerdrSocket
	}
}

func copyAgentOwnership(entry *model.Entry, agent herdr.Agent) {
	entry.WorkspaceID = agent.WorkspaceID
	entry.PaneID = agent.PaneID
	entry.AgentSession = agent.Session.Value
	entry.HerdrSession = agent.HerdrSession
	entry.HerdrSocket = agent.HerdrSocket
}

func (a app) persistEntry(path string, entry model.Entry) error {
	locked := false
	err := a.store.WithLock(func(state *model.State) error {
		for _, e := range state.Entries {
			if e.Task == entry.Task {
				return fmt.Errorf("task %q is already tracked", entry.Task)
			}
			if filepath.Clean(e.Worktree) == path {
				return fmt.Errorf("worktree is already tracked by task %q", e.Task)
			}
		}
		if err := a.git.Lock(path, guard.ExpectedLock(entry.Task)); err != nil {
			return fmt.Errorf("lock worktree: %w", err)
		}
		locked = true
		state.Entries = append(state.Entries, entry)
		return nil
	})
	if err != nil && locked {
		return errors.Join(err, func() error {
			if unlockErr := a.git.Unlock(path); unlockErr != nil {
				return fmt.Errorf("rollback worktree lock: %w", unlockErr)
			}
			return nil
		}())
	}
	if err == nil {
		fmt.Fprintf(a.out, "tracked %s at %s\n", entry.Task, entry.Worktree)
	}
	return err
}

type report struct {
	Tasks   []guard.Status `json:"tasks"`
	Orphans []guard.Orphan `json:"orphans"`
}

func (a app) reconcile(state model.State, older time.Duration) report {
	live := a.herdr.AllLive()
	rep := report{Tasks: []guard.Status{}, Orphans: []guard.Orphan{}}
	byRepo := map[string][]gitx.Worktree{}
	known := map[string]bool{}
	knownEntries := append([]model.Entry{}, state.Entries...)
	for _, tombstone := range state.Tombstones {
		knownEntries = append(knownEntries, tombstone.Entry)
	}
	for _, e := range knownEntries {
		if _, ok := byRepo[e.RepoRoot]; !ok {
			w, err := a.git.Worktrees(e.RepoRoot)
			if err == nil {
				byRepo[e.RepoRoot] = w
				known[e.RepoRoot] = true
			} else {
				byRepo[e.RepoRoot] = nil
			}
		}
	}
	for _, e := range state.Entries {
		clean, ce := a.git.Clean(e.Worktree)
		currentHead := ""
		for _, wt := range byRepo[e.RepoRoot] {
			if herdr.SamePath(wt.Path, e.Worktree) {
				currentHead = wt.Head
				break
			}
		}
		merged, me := false, error(nil)
		if currentHead == "" {
			me = errors.New("current worktree HEAD is unknown")
		} else {
			merged, me = a.git.Merged(e.RepoRoot, currentHead, e.Base)
		}
		rep.Tasks = append(rep.Tasks, guard.Evaluate(e, byRepo[e.RepoRoot], live, a.now(), older, clean, merged, known[e.RepoRoot] && ce == nil && me == nil))
	}
	for repo, wts := range byRepo {
		rep.Orphans = append(rep.Orphans, guard.FindOrphans(state.Entries, repo, wts)...)
	}
	sort.Slice(rep.Tasks, func(i, j int) bool { return rep.Tasks[i].Entry.Task < rep.Tasks[j].Entry.Task })
	sort.Slice(rep.Orphans, func(i, j int) bool { return rep.Orphans[i].Worktree < rep.Orphans[j].Worktree })
	return rep
}
func (a app) list(args []string) error {
	f := flags("list")
	asJSON := f.Bool("json", false, "JSON output")
	if err := f.Parse(args); err != nil {
		return err
	}
	state, err := a.store.Load()
	if err != nil {
		return err
	}
	rep := a.reconcile(state, 0)
	if *asJSON {
		return json.NewEncoder(a.out).Encode(rep)
	}
	printReport(a.out, rep)
	return nil
}
func printReport(w io.Writer, rep report) {
	fmt.Fprintln(w, "TASK\tSTATE\tHERDR\tWORKTREE\tSUMMARY")
	for _, s := range rep.Tasks {
		state := "blocked"
		if s.Entry.DoneAt == nil {
			state = "active"
		} else if s.Eligible() {
			state = "cleanup-ready"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", s.Entry.Task, state, s.Herdr, s.Entry.Worktree, s.Entry.Summary)
	}
	for _, o := range rep.Orphans {
		fmt.Fprintf(w, "ORPHAN\tuntracked\tunknown\t%s\t%s\n", o.Worktree, o.Branch)
	}
}

func findEntry(state model.State, task string) (model.Entry, error) {
	var found []model.Entry
	for _, e := range state.Entries {
		if e.Task == task {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		return model.Entry{}, fmt.Errorf("task %q has %d tracked entries; refusing to guess", task, len(found))
	}
	return found[0], nil
}
func (a app) focus(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: focus <task>")
	}
	state, err := a.store.Load()
	if err != nil {
		return err
	}
	e, err := findEntry(state, args[0])
	if err != nil {
		return err
	}
	live := a.herdr.AllLive()
	if !live.Available {
		return errors.New("one or more running Herdr sessions could not be queried")
	}
	if e.HerdrSocket == "" {
		return errors.New("tracked task has no exact Herdr session identity; refusing to guess")
	}
	if e.AgentSession != "" {
		var matches []herdr.Agent
		for _, x := range live.Agents {
			if herdr.SamePath(x.HerdrSocket, e.HerdrSocket) && x.Session.Value == e.AgentSession {
				matches = append(matches, x)
			}
		}
		if len(matches) == 1 {
			return a.herdr.FocusAgent(e.HerdrSocket, matches[0].PaneID)
		}
		if len(matches) > 1 {
			return errors.New("multiple live agents match the recorded session")
		}
	}
	matches := 0
	for _, w := range live.Workspaces {
		if herdr.SamePath(w.HerdrSocket, e.HerdrSocket) && w.ID == e.WorkspaceID {
			matches++
		}
	}
	if matches == 1 {
		return a.herdr.FocusWorkspace(e.HerdrSocket, e.WorkspaceID)
	}
	return errors.New("no unique recorded live workspace or agent; refusing to guess")
}
func (a app) done(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: done <task>")
	}
	return a.store.WithLock(func(s *model.State) error {
		matches := 0
		now := a.now().UTC()
		for i := range s.Entries {
			if s.Entries[i].Task == args[0] {
				matches++
				s.Entries[i].DoneAt = &now
				s.Entries[i].UpdatedAt = now
			}
		}
		if matches != 1 {
			return fmt.Errorf("task %q has %d tracked entries", args[0], matches)
		}
		fmt.Fprintf(a.out, "marked %s done\n", args[0])
		return nil
	})
}

func (a app) gc(args []string) error {
	f := flags("gc")
	dry := f.Bool("dry-run", false, "preview only")
	apply := f.Bool("apply", false, "remove eligible worktrees")
	older := f.String("older-than", "336h", "minimum done age")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *dry && *apply {
		return errors.New("choose either --dry-run or --apply")
	}
	duration, err := time.ParseDuration(*older)
	if err != nil {
		return err
	}
	if duration < 0 {
		return errors.New("--older-than must not be negative")
	}
	if !*apply {
		*dry = true
	}
	_ = dry
	return a.store.WithLockSave(func(state *model.State) error {
		rep := a.reconcile(*state, duration)
		var operationErrors []error
		for _, s := range rep.Tasks {
			if !s.Eligible() {
				fmt.Fprintf(a.out, "KEEP %s: %s\n", s.Entry.Task, strings.Join(s.Reasons, "; "))
				continue
			}
			if !*apply {
				fmt.Fprintf(a.out, "REMOVE %s: %s\n", s.Entry.Task, s.Entry.Worktree)
				continue
			}
			if err := a.git.Unlock(s.Entry.Worktree); err != nil {
				operationErrors = append(operationErrors, fmt.Errorf("unlock %s: %w", s.Entry.Task, err))
				continue
			}
			if err := a.git.Remove(s.Entry.RepoRoot, s.Entry.Worktree); err != nil {
				lockErr := a.git.Lock(s.Entry.Worktree, guard.ExpectedLock(s.Entry.Task))
				if lockErr != nil {
					operationErrors = append(operationErrors, fmt.Errorf("remove %s failed (%v) and re-lock failed (%v)", s.Entry.Task, err, lockErr))
					continue
				}
				operationErrors = append(operationErrors, fmt.Errorf("remove %s failed; worktree re-locked: %w", s.Entry.Task, err))
				continue
			}
			now := a.now().UTC()
			state.Tombstones = append(state.Tombstones, model.Tombstone{Entry: s.Entry, RemovedAt: now})
			for i, e := range state.Entries {
				if e.Task == s.Entry.Task {
					state.Entries = append(state.Entries[:i], state.Entries[i+1:]...)
					break
				}
			}
			fmt.Fprintf(a.out, "REMOVED %s: %s\n", s.Entry.Task, s.Entry.Worktree)
		}
		return errors.Join(operationErrors...)
	})
}

func (a app) doctor(args []string) error {
	if len(args) != 0 {
		return errors.New("doctor takes no arguments")
	}
	fmt.Fprintf(a.out, "herdr-worktree-guard %s\nstate: %s\n", version, a.storeDir)
	healthy := true
	for _, tool := range []string{"git", "herdr"} {
		out, err := runner.Exec{}.Run(tool, "--version")
		if err != nil {
			fmt.Fprintf(a.out, "%s: unavailable (%v)\n", tool, err)
			healthy = false
		} else {
			fmt.Fprintf(a.out, "%s: %s\n", tool, strings.TrimSpace(string(out)))
		}
	}
	live := a.herdr.AllLive()
	running := 0
	for _, session := range live.Sessions {
		if session.Running {
			running++
		}
	}
	if !live.Available {
		fmt.Fprintf(a.out, "Herdr sessions: ERROR: one or more running sessions could not be queried\n")
		healthy = false
	} else {
		fmt.Fprintf(a.out, "Herdr sessions: ok (%d running)\n", running)
	}
	if s, err := a.store.Load(); err != nil {
		fmt.Fprintf(a.out, "state health: ERROR: %v\n", err)
		healthy = false
	} else if err := guard.ValidateUnique(s.Entries); err != nil {
		fmt.Fprintf(a.out, "state health: ERROR: %v\n", err)
		healthy = false
	} else {
		fmt.Fprintf(a.out, "state health: ok (%d tracked, %d tombstones)\n", len(s.Entries), len(s.Tombstones))
	}
	if !healthy {
		return errors.New("doctor found problems")
	}
	return nil
}
func (a app) tui(args []string) error {
	if len(args) != 0 {
		return errors.New("tui takes no arguments")
	}
	in := bufio.NewScanner(os.Stdin)
	for {
		fmt.Fprint(a.out, "\x1b[2J\x1b[HHerdr Worktree Guard (r refresh, f NUMBER focus, q quit)\n\n")
		s, err := a.store.Load()
		if err != nil {
			return err
		}
		rep := a.reconcile(s, 336*time.Hour)
		for i, x := range rep.Tasks {
			fmt.Fprintf(a.out, "%2d  %-16s %-8s %s\n", i+1, x.Entry.Task, x.Herdr, x.Entry.Summary)
		}
		for _, o := range rep.Orphans {
			fmt.Fprintf(a.out, " --  ORPHAN          unknown  %s\n", o.Worktree)
		}
		fmt.Fprint(a.out, "> ")
		if !in.Scan() {
			return in.Err()
		}
		fields := strings.Fields(in.Text())
		if len(fields) == 0 || fields[0] == "r" {
			continue
		}
		if fields[0] == "q" {
			return nil
		}
		if len(fields) == 2 && fields[0] == "f" {
			n, err := strconv.Atoi(fields[1])
			if err != nil || n < 1 || n > len(rep.Tasks) {
				fmt.Fprintln(a.err, "invalid task number")
				continue
			}
			if err := a.focus([]string{rep.Tasks[n-1].Entry.Task}); err != nil {
				fmt.Fprintln(a.err, err)
			}
		}
	}
}
