package gitx

import "testing"

func TestParseWorktrees(t *testing.T) {
	input := []byte("worktree /repo\nHEAD aaa\nbranch refs/heads/main\n\nworktree /repo/.wt/x\nHEAD bbb\nbranch refs/heads/feat/x\nlocked herdr-worktree-guard task=42\n\n")
	wts, err := ParseWorktrees(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(wts) != 2 || wts[1].Branch != "feat/x" || wts[1].LockReason != "herdr-worktree-guard task=42" {
		t.Fatalf("unexpected parse: %#v", wts)
	}
}
func TestParseWorktreesRejectsMalformed(t *testing.T) {
	if _, err := ParseWorktrees([]byte("HEAD abc\n")); err == nil {
		t.Fatal("expected error")
	}
}
