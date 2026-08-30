# Repository Guidelines

- Keep this plugin safety-focused. Do not add boards, cards, pipelines, issue sync, or agent dispatch.
- Treat Herdr and Git CLI output as untrusted external state. Unknown state must block cleanup.
- Never add forced worktree or branch deletion.
- Keep the implementation Linux-compatible and prefer the Go standard library.
- Tests must use temporary repositories, never a developer's real worktrees.
