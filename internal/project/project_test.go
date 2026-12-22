package project

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	args = append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestFindFromWorktree(t *testing.T) {
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(tmp, "repo")
	git(t, tmp, "init", "-q", root)
	git(t, root, "commit", "-q", "--allow-empty", "-m", "init")
	wt := filepath.Join(tmp, "repo-wt", "T1-x")
	git(t, root, "worktree", "add", "-q", "-b", "agent/T1-x", wt)

	p, err := Find(wt)
	if err != nil {
		t.Fatal(err)
	}
	if p.Root != root {
		t.Fatalf("root = %q, want %q", p.Root, root)
	}
	if got := p.Worktree("T1-x"); got != wt {
		t.Fatalf("worktree = %q, want %q", got, wt)
	}
}
