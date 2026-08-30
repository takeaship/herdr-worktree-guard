# Herdr Worktree Guard

Herdr Worktree Guard is a small, safety-focused Herdr plugin for remembering which task owns a Git linked worktree and removing completed worktrees only when independently observed Git and Herdr state agrees that removal is safe.

It is deliberately not a project manager. It does not implement boards, cards, pipelines, GitHub or Linear synchronization, agent dispatch, retries, or prompts.

## Safety model

`track` records the task, repository, branch, worktree, base ref, commit, Herdr workspace and pane, and agent session when one can be matched exactly. State is atomically written as JSON under a Linux process lock. The linked worktree is protected with Git's native worktree lock using the reason `herdr-worktree-guard task=<task-id>`.

Cleanup is dry-run by default. A worktree is eligible only when all of these are true:

- it is a tracked, present linked worktree, never the primary checkout;
- the task was explicitly marked done and has aged past the configured duration;
- the worktree is clean;
- its current HEAD is merged into its recorded base;
- no recorded Herdr workspace or matching agent is live;
- the worktree has the exact lock owned by this plugin.

Unavailable, ambiguous, malformed, or unowned state blocks cleanup. The plugin has no force option and never deletes branches. Successful removal retains an audit tombstone. If removal fails after unlocking, the plugin attempts to restore its exact lock and reports the failure. Untracked linked worktrees in every known repository are displayed as orphans and are never modified.

## Architecture

The plugin uses only the public `git` and `herdr` command-line interfaces. It does not read or mutate Herdr's internal database.

```text
task metadata ── state.json
      │
      ├── git worktree/status/merge-base
      └── herdr workspace list/agent list
                     │
               conservative GC
```

State is stored in the unique `HERDR_WORKTREE_GUARD_STATE_DIR` override when set, then `HERDR_PLUGIN_STATE_DIR` when Herdr provides it. Outside the plugin it uses `$XDG_STATE_HOME/herdr-worktree-guard`, or `~/.local/state/herdr-worktree-guard`.

## Installation

Herdr 0.8.0 or newer, Git, Go, and Linux are required.

```sh
herdr plugin install takeaship/herdr-worktree-guard
```

For local development:

```sh
herdr plugin link "$PWD"
```

The manifest build step runs `scripts/build.sh` and places the executable under `bin/`.

## Usage

Run `track` from a linked worktree. Pass `--base` when the repository has no recognizable `main` or `master` ref.

```sh
herdr-worktree-guard track --task 123 --summary "Fix cleanup race" --base main
herdr-worktree-guard list
herdr-worktree-guard inspect --json
herdr-worktree-guard focus 123
herdr-worktree-guard done 123
herdr-worktree-guard gc --older-than 48h
herdr-worktree-guard gc --apply --older-than 48h
herdr-worktree-guard doctor
```

`gc` and `gc --dry-run` are equivalent. Only `gc --apply` removes an eligible worktree.

The plugin action **Worktree Guard: open** opens the compact popup. Inside it, use `r` to refresh, `f NUMBER` to focus a task, and `q` to quit. No keybinding is installed.

## Coexistence with nelsonPires5/herdr-board

This plugin is intentionally complementary to `nelsonPires5/herdr-board`:

- Herdr Board owns project organization, cards, and agent workflow.
- Worktree Guard owns only worktree ownership evidence and conservative cleanup.
- Worktree Guard never reads or writes Herdr Board's state, creates its cards, or mutates its panes or agents.
- The plugin ID, action ID, pane entrypoint, executable name, state directory, and environment variables are distinct.
- Worktree Guard installs no default keybinding, avoiding keybinding collisions.

A task or card identifier may be reused as `--task`; this is a human-readable correlation, not shared mutable state.

## Development

```sh
gofmt -w .
go vet ./...
go test ./...
go build ./cmd/herdr-worktree-guard
```

Tests create repositories and linked worktrees only under temporary directories.

## License

[MIT](LICENSE)
