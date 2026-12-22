package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/n3rsti/delegate/internal/config"
	"github.com/n3rsti/delegate/internal/handoff"
	"github.com/n3rsti/delegate/internal/mux"
	"github.com/n3rsti/delegate/internal/project"
	"github.com/spf13/cobra"
)

// fallbackDiff runs in the right split when diff_command is not installed.
const fallbackDiff = "while :; do clear; git -c color.ui=always status -s; echo; git -c color.ui=always diff --stat; sleep 2; done"

// workerScript starts the worker with the prompt in $1. On a directory the
// opencode background service has not loaded yet, `opencode --prompt` often
// sends the prompt before default_agent is applied, so the worker runs as the
// build agent. Loading the agents for the worktree first avoids that (seen on
// opencode v2.4.1).
const workerScript = `opencode debug agents >/dev/null 2>&1; exec opencode --prompt "$1"`

// git runs git in dir and returns its trimmed output.
func git(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func newStartCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "start",
		Short: "Open the orchestrator in a tmux window",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			p, err := openProject()
			if err != nil {
				return err
			}
			m, err := mux.NewTmux(filepath.Base(p.Root))
			if err != nil {
				return err
			}
			// The orchestrator is the default agent through an excluded
			// <repo>/.opencode/opencode.jsonc written by init.
			if err := m.OpenTab("orchestrator", p.Root, []string{"opencode"}); err != nil {
				return err
			}
			return m.Attach()
		},
	}
}

// handoffCmd builds a command that runs fn on the handoffs given as arguments.
// It checks that every handoff has one of the allowed statuses before running
// fn on any of them.
func handoffCmd(use, short string, allowed []string, fn func(project.Paths, mux.Multiplexer, *handoff.Handoff) error) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := openProject()
			if err != nil {
				return err
			}
			hs := make([]*handoff.Handoff, len(args))
			for i, id := range args {
				if hs[i], err = handoff.Find(p.HandoffsDir, id); err != nil {
					return err
				}
				if !slices.Contains(allowed, hs[i].Status) {
					return fmt.Errorf("%s: status is %s, want %s", hs[i].ID, hs[i].Status, strings.Join(allowed, " or "))
				}
			}
			m, err := mux.NewTmux(filepath.Base(p.Root))
			if err != nil {
				return err
			}
			for _, h := range hs {
				if err := fn(p, m, h); err != nil {
					return fmt.Errorf("%s: %w", h.ID, err)
				}
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", h.ID, h.Status); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func newDispatchCmd() *cobra.Command {
	var base string
	cmd := handoffCmd("dispatch <id>...", "Start a worker for each pending handoff in its own worktree and tab",
		[]string{handoff.Pending},
		func(p project.Paths, m mux.Multiplexer, h *handoff.Handoff) error {
			cfg, err := config.Load(p.ConfigPath)
			if err != nil {
				return err
			}
			return dispatch(p, m, h, base, cfg.DiffCommand)
		})
	cmd.Flags().StringVar(&base, "base", "HEAD", "ref the worktree branch starts from")
	return cmd
}

func newCloseCmd() *cobra.Command {
	return handoffCmd("close <id>", "Mark a landed handoff done and remove its tab, worktree and branch",
		[]string{handoff.Running}, closeHandoff)
}

func newRejectCmd() *cobra.Command {
	return handoffCmd("reject <id>", "Mark a handoff rejected and discard its tab, worktree and branch",
		[]string{handoff.Pending, handoff.Running}, reject)
}

func dispatch(p project.Paths, m mux.Multiplexer, h *handoff.Handoff, base, diffCmd string) error {
	wt := p.Worktree(h.Name())
	if _, err := git(p.Root, "worktree", "add", "-q", "-b", project.Branch(h.Name()), wt, base); err != nil {
		return err
	}
	prompt := fmt.Sprintf("Read %s and do that task in this worktree (%s). "+
		"Do not commit or stage anything; leave all changes unstaged for review. "+
		"When finished, write your report to %s: what you changed and why, "+
		"what you verified (commands and results), open questions, suggested follow-ups.",
		h.Path, wt, p.Report(h.Name()))
	diff := []string{"sh", "-c", fallbackDiff}
	if f := strings.Fields(diffCmd); len(f) > 0 {
		if _, err := exec.LookPath(f[0]); err == nil {
			diff[2] = diffCmd
		}
	}
	err := m.OpenTab(h.ID, wt, []string{"sh", "-c", workerScript, "sh", prompt})
	if err == nil {
		err = m.SplitRight(h.ID, wt, diff)
	}
	if err != nil {
		tabErr, tdErr := teardown(p, m, h, true)
		return errors.Join(err, tabErr, tdErr)
	}
	h.Status = handoff.Running
	return h.Save()
}

func closeHandoff(p project.Paths, m mux.Multiplexer, h *handoff.Handoff) error {
	wt := p.Worktree(h.Name())
	if out, err := git(wt, "status", "--porcelain"); err != nil {
		return err
	} else if out != "" {
		return fmt.Errorf("%s has uncommitted changes:\n%s", wt, out)
	}
	// The work landed if merging the branch into the target changes nothing.
	// Unlike git cherry this does not depend on the context lines around a
	// change, so a cherry-pick next to other new lines on the target counts too.
	branch := project.Branch(h.Name())
	// rev-parse also checks both refs: merge-tree exits 1 for an unknown ref,
	// the same as for a conflict.
	refs, err := git(p.Root, "rev-parse", h.TargetBranch+"^{tree}", branch+"^{commit}")
	if err != nil {
		return err
	}
	want, _, _ := strings.Cut(refs, "\n")
	// Now exit 1 can only be a conflict, which means the work is not there.
	got, err := git(p.Root, "merge-tree", "--write-tree", h.TargetBranch, branch)
	if ee := (*exec.ExitError)(nil); err != nil && (!errors.As(err, &ee) || ee.ExitCode() != 1) {
		return err
	}
	if err != nil || got != want {
		return fmt.Errorf("%s has changes not on %s", branch, h.TargetBranch)
	}
	tabErr, err := teardown(p, m, h, false)
	if err != nil {
		return errors.Join(tabErr, err)
	}
	h.Status = handoff.Done
	return errors.Join(tabErr, h.Save())
}

func reject(p project.Paths, m mux.Multiplexer, h *handoff.Handoff) error {
	var tabErr, err error
	if h.Status == handoff.Running {
		tabErr, err = teardown(p, m, h, true)
	}
	if err != nil {
		return errors.Join(tabErr, err)
	}
	h.Status = handoff.Rejected
	return errors.Join(tabErr, h.Save())
}

// teardown closes the handoff's tab, removes its worktree and deletes its
// branch. It tries every step even when an earlier one fails, so a broken tmux
// does not leave a worktree and branch that block the next dispatch. A
// worktree or branch that is already gone counts as removed. The tab error is
// returned apart, since the handoff's status can still be saved without it.
func teardown(p project.Paths, m mux.Multiplexer, h *handoff.Handoff, force bool) (tabErr, err error) {
	tabErr = m.CloseTab(h.ID)
	wt := p.Worktree(h.Name())
	if _, e := os.Stat(wt); !errors.Is(e, fs.ErrNotExist) {
		args := []string{"worktree", "remove"}
		if force {
			args = append(args, "--force")
		}
		_, err = git(p.Root, append(args, wt)...)
	}
	branch := project.Branch(h.Name())
	if _, e := git(p.Root, "rev-parse", "--verify", "-q", "refs/heads/"+branch); e == nil {
		_, e = git(p.Root, "branch", "-D", branch)
		err = errors.Join(err, e)
	}
	return tabErr, err
}
