// Package cli wires the delegate commands together.
package cli

import "github.com/spf13/cobra"

// Version is set at build time with -ldflags "-X github.com/n3rsti/delegate/internal/cli.Version=...".
var Version = "dev"

func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "delegate",
		Short:         "Run multi-agent coding workflows: plan, dispatch workers, review, commit",
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(newInitCmd())
	root.AddCommand(newHandoffCmd(), newStatusCmd(), newShowCmd())
	root.AddCommand(newStartCmd(), newDispatchCmd(), newCloseCmd(), newRejectCmd())
	return root
}
