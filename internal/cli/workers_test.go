package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/n3rsti/delegate/internal/handoff"
	"github.com/n3rsti/delegate/internal/project"
)

type fakeMux struct{ calls []string }

func (f *fakeMux) OpenTab(name, dir string, command []string) error {
	f.calls = append(f.calls, "open "+name+" "+dir+" "+command[0])
	return nil
}

func (f *fakeMux) SplitRight(tab, dir string, command []string) error {
	f.calls = append(f.calls, "split "+tab+" "+dir+" "+strings.Join(command, " "))
	return nil
}

func (f *fakeMux) CloseTab(name string) error {
	f.calls = append(f.calls, "close "+name)
	return nil
}

func (f *fakeMux) Attach() error { return nil }

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// dispatched sets up a repo on main with one handoff dispatched through a fake mux.
func dispatched(t *testing.T) (project.Paths, *fakeMux, *handoff.Handoff) {
	t.Helper()
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := project.New(filepath.Join(tmp, "repo"))
	run(t, tmp, "init", "-q", "-b", "main", p.Root)
	run(t, p.Root, "commit", "-q", "--allow-empty", "-m", "init")
	if err := os.MkdirAll(p.HandoffsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	h, err := handoff.Create(p.HandoffsDir, "Add x", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := &fakeMux{}
	if err := dispatch(p, m, h, "HEAD", "no-such-diff-tool"); err != nil {
		t.Fatal(err)
	}
	return p, m, h
}

func status(t *testing.T, h *handoff.Handoff) string {
	t.Helper()
	h, err := handoff.Load(h.Path)
	if err != nil {
		t.Fatal(err)
	}
	return h.Status
}

func TestDispatch(t *testing.T) {
	p, m, h := dispatched(t)
	wt := p.Worktree("T1-add-x")
	if got := run(t, wt, "branch", "--show-current"); got != "agent/T1-add-x" {
		t.Fatalf("branch = %q", got)
	}
	want := []string{"open T1 " + wt + " sh", "split T1 " + wt + " sh -c " + fallbackDiff}
	if strings.Join(m.calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls = %q", m.calls)
	}
	if s := status(t, h); s != handoff.Running {
		t.Fatalf("status = %s", s)
	}
}

func TestDispatchChecksAllStatusesFirst(t *testing.T) {
	p, _, _ := dispatched(t) // T1 is running
	h2, err := handoff.Create(p.HandoffsDir, "Add y", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(p.Root)
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"dispatch", "T2", "T1"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "T1: status is running") {
		t.Fatalf("err = %v", err)
	}
	if s := status(t, h2); s != handoff.Pending {
		t.Fatalf("T2 status = %s", s)
	}
	if _, err := os.Stat(p.Worktree(h2.Name())); !os.IsNotExist(err) {
		t.Fatalf("T2 worktree created: %v", err)
	}
}

func TestCloseRefusesChanges(t *testing.T) {
	p, m, h := dispatched(t)
	if err := os.WriteFile(filepath.Join(p.Worktree(h.Name()), "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := closeHandoff(p, m, h); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("err = %v", err)
	}
}

func TestCloseNeedsLandedCommits(t *testing.T) {
	p, m, h := dispatched(t)
	wt := p.Worktree(h.Name())
	if err := os.WriteFile(filepath.Join(wt, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, wt, "add", "x")
	run(t, wt, "commit", "-q", "-m", "x")
	if err := closeHandoff(p, m, h); err == nil || !strings.Contains(err.Error(), "not on main") {
		t.Fatalf("err = %v", err)
	}

	run(t, p.Root, "commit", "-q", "--allow-empty", "-m", "other")
	run(t, p.Root, "cherry-pick", "agent/T1-add-x")
	if err := closeHandoff(p, m, h); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree still there: %v", err)
	}
	if out := run(t, p.Root, "branch", "--list", "agent/*"); out != "" {
		t.Fatalf("branch left: %s", out)
	}
	if s := status(t, h); s != handoff.Done || m.calls[len(m.calls)-1] != "close T1" {
		t.Fatalf("status = %s, calls = %q", s, m.calls)
	}
}

func TestReject(t *testing.T) {
	p, m, h := dispatched(t)
	wt := p.Worktree(h.Name())
	if err := os.WriteFile(filepath.Join(wt, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := reject(p, m, h); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree still there: %v", err)
	}
	if out := run(t, p.Root, "branch", "--list", "agent/*"); out != "" {
		t.Fatalf("branch left: %s", out)
	}
	if s := status(t, h); s != handoff.Rejected {
		t.Fatalf("status = %s", s)
	}
}
