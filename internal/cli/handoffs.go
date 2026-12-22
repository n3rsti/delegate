package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/n3rsti/delegate/internal/handoff"
	"github.com/n3rsti/delegate/internal/project"
	"github.com/spf13/cobra"
)

// openProject finds the main repo from the working directory and checks that
// delegate init has been run there.
func openProject() (project.Paths, error) {
	wd, err := os.Getwd()
	if err != nil {
		return project.Paths{}, err
	}
	p, err := project.Find(wd)
	if err != nil {
		return p, err
	}
	if _, err := os.Stat(p.DelegateDir); err != nil {
		return p, fmt.Errorf("%s not found, run `delegate init` first", p.DelegateDir)
	}
	return p, nil
}

func newHandoffCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "handoff", Short: "Manage handoff files"}
	var title, target string
	var deps []string
	create := &cobra.Command{
		Use:   "create",
		Short: "Create a handoff with the next free ID and print its path",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := openProject()
			if err != nil {
				return err
			}
			if target == "" {
				out, err := exec.Command("git", "-C", p.Root, "branch", "--show-current").Output()
				target = strings.TrimSpace(string(out))
				if err != nil || target == "" {
					return errors.New("cannot tell the main repo's current branch, pass --target-branch")
				}
			}
			for i, d := range deps {
				deps[i] = strings.ToUpper(d)
			}
			h, err := handoff.Create(p.HandoffsDir, title, target, deps)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), h.Path)
			return err
		},
	}
	create.Flags().StringVar(&title, "title", "", "handoff title (required)")
	create.Flags().StringVar(&target, "target-branch", "", "branch the work lands on (default: main repo's current branch)")
	create.Flags().StringSliceVar(&deps, "depends-on", nil, "IDs this handoff depends on, e.g. T1,T2")
	_ = create.MarkFlagRequired("title")
	cmd.AddCommand(create)
	return cmd
}

const reportReady = "report ready"

var statusOrder = map[string]int{reportReady: 0, handoff.Running: 1, handoff.Pending: 2, handoff.Done: 3, handoff.Rejected: 3}

// formatStatus returns one line per handoff: report ready (running with a report
// file) first, then running, pending, and done or rejected last. Handoffs keep
// ID order within a group.
func formatStatus(p project.Paths, hs []*handoff.Handoff) string {
	status := make(map[*handoff.Handoff]string, len(hs))
	for _, h := range hs {
		status[h] = h.Status
		if _, err := os.Stat(p.Report(h.Name())); err == nil && h.Status == handoff.Running {
			status[h] = reportReady
		}
	}
	sort.SliceStable(hs, func(i, j int) bool { return statusOrder[status[hs[i]]] < statusOrder[status[hs[j]]] })
	var b strings.Builder
	for _, h := range hs {
		fmt.Fprintf(&b, "%-5s %-13s %s\n", h.ID, status[h], h.Title)
	}
	return b.String()
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "List handoffs and their status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := openProject()
			if err != nil {
				return err
			}
			hs, err := handoff.List(p.HandoffsDir)
			if err != nil {
				return err
			}
			_, err = io.WriteString(cmd.OutOrStdout(), formatStatus(p, hs))
			return err
		},
	}
}

func newShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "Print a handoff, its worktree and branch, and its report if there is one",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := openProject()
			if err != nil {
				return err
			}
			h, err := handoff.Find(p.HandoffsDir, args[0])
			if err != nil {
				return err
			}
			data, err := os.ReadFile(h.Path)
			if err != nil {
				return err
			}
			out := fmt.Sprintf("%s\n%s\nWorktree: %s\nBranch:   %s\n", h.Path, data, p.Worktree(h.Name()), project.Branch(h.Name()))
			if report, err := os.ReadFile(p.Report(h.Name())); err == nil {
				out += fmt.Sprintf("\nReport: %s\n%s", p.Report(h.Name()), report)
			}
			_, err = io.WriteString(cmd.OutOrStdout(), out)
			return err
		},
	}
}
