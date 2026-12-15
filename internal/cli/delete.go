package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newDeleteCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <code|id>...",
		Short: "Delete one or more tasks and their time entries",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			deleted, err := svcs.task.BatchDelete(cmd.Context(), args)
			if err != nil {
				return err
			}

			for _, task := range deleted {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Deleted %s: %s\n", task.Code, task.Title); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
