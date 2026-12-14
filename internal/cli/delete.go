package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newDeleteCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <code|id>",
		Short: "Delete a task and its time entries",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			task, err := svcs.task.GetTask(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := svcs.task.DeleteTask(cmd.Context(), task.Code); err != nil {
				return err
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Deleted %s: %s\n", task.Code, task.Title)
			return err
		},
	}
}
