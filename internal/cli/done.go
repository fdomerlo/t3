package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newDoneCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "done <code|id>",
		Short: "Mark a task as done",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			taskSvc, _, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			task, err := taskSvc.CompleteTask(cmd.Context(), args[0])
			if err != nil {
				return err
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Completed %s: %s\n", task.Code, task.Title)
			return err
		},
	}
}
