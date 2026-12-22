// Package project knows where delegate keeps its files for a repository.
package project

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// Paths holds the absolute locations delegate uses for one repository.
type Paths struct {
	Root            string // main repo, also when called from inside a worktree
	DelegateDir     string
	HandoffsDir     string
	ReportsDir      string
	ConfigPath      string
	CommitRulesPath string
	WorktreesDir    string // sibling folder <parent>/<repo>-wt
}

// Find returns the paths for the repository that contains dir. From inside a
// worktree it still resolves to the main repo.
func Find(dir string) (Paths, error) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return Paths{}, fmt.Errorf("%s is not inside a git repository", dir)
	}
	return New(filepath.Dir(strings.TrimSpace(string(out)))), nil
}

// New returns the paths for the main repo at root.
func New(root string) Paths {
	d := filepath.Join(root, ".delegate")
	return Paths{
		Root:            root,
		DelegateDir:     d,
		HandoffsDir:     filepath.Join(d, "handoffs"),
		ReportsDir:      filepath.Join(d, "reports"),
		ConfigPath:      filepath.Join(d, "config.yaml"),
		CommitRulesPath: filepath.Join(d, "commit-rules.md"),
		WorktreesDir:    filepath.Join(filepath.Dir(root), filepath.Base(root)+"-wt"),
	}
}

// The helpers below take a handoff name, "<id>-<slug>".

// Worktree returns the worktree directory for a handoff.
func (p Paths) Worktree(name string) string { return filepath.Join(p.WorktreesDir, name) }

// Report returns the report file a worker writes for a handoff.
func (p Paths) Report(name string) string { return filepath.Join(p.ReportsDir, name+".md") }

// Branch returns the branch a worker uses for a handoff.
func Branch(name string) string { return "agent/" + name }
