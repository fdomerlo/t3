package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

func newDoneCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "done <code|id>...",
		Short: "Mark one or more tasks as done",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			doneStatus := domain.StatusDone
			tasks, err := svcs.task.BatchUpdate(cmd.Context(), service.BatchUpdateInput{
				Refs:   args,
				Status: &doneStatus,
			})
			if err != nil {
				return err
			}

			for _, task := range tasks {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Completed %s: %s\n", task.Code, task.Title); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
