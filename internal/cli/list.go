package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

func newListCmd(rt *appRuntime) *cobra.Command {
	var (
		statusRaw  string
		projectKey string
	)

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List tasks",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var statusPtr *domain.TaskStatus
			if strings.TrimSpace(statusRaw) != "" {
				parsed, err := domain.ParseTaskStatus(statusRaw)
				if err != nil {
					return err
				}
				statusPtr = &parsed
			}

			taskSvc, _, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			tasks, err := taskSvc.ListTasks(cmd.Context(), domain.TaskFilter{
				ProjectKey: projectKey,
				Status:     statusPtr,
			})
			if err != nil {
				return err
			}

			if len(tasks) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "No tasks found.")
				return err
			}

			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 2, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "CODE\tSTATUS\tPRIORITY\tEST\tTITLE")
			for _, t := range tasks {
				_, _ = fmt.Fprintf(
					tw,
					"%s\t%s\t%s\t%s\t%s\n",
					t.Code,
					t.Status,
					t.Priority.String(),
					FormatEstimate(t.EstimateMinutes),
					t.Title,
				)
			}
			return tw.Flush()
		},
	}

	cmd.Flags().StringVarP(&statusRaw, "status", "s", "", "Filter by status (backlog|todo|in_progress|done|canceled)")
	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Filter by project key")

	return cmd
}
