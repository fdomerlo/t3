package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

func newAddCmd(rt *appRuntime) *cobra.Command {
	var (
		projectKey  string
		estimateRaw string
		description string
		priorityRaw string
		statusRaw   string
	)

	cmd := &cobra.Command{
		Use:   "add <title...>",
		Short: "Create a new task",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			estMinutes, err := ParseEstimateMinutes(estimateRaw)
			if err != nil {
				return err
			}

			priority := domain.PriorityNone
			if strings.TrimSpace(priorityRaw) != "" {
				priority, err = domain.ParsePriority(priorityRaw)
				if err != nil {
					return err
				}
			}

			status := domain.StatusTodo
			if strings.TrimSpace(statusRaw) != "" {
				status, err = domain.ParseTaskStatus(statusRaw)
				if err != nil {
					return err
				}
			}

			taskSvc, _, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			title := strings.Join(args, " ")
			task, err := taskSvc.CreateTask(cmd.Context(), service.CreateTaskInput{
				ProjectKey:      projectKey,
				Title:           title,
				Description:     description,
				Status:          status,
				Priority:        priority,
				EstimateMinutes: estMinutes,
			})
			if err != nil {
				return err
			}

			if task.EstimateMinutes > 0 {
				_, err = fmt.Fprintf(
					cmd.OutOrStdout(),
					"Created %s: %s (est: %s)\n",
					task.Code,
					task.Title,
					FormatEstimate(task.EstimateMinutes),
				)
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created %s: %s\n", task.Code, task.Title)
			return err
		},
	}

	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Project key (defaults to CORE)")
	cmd.Flags().StringVarP(&estimateRaw, "estimate", "e", "", "Time estimate (e.g. 30m, 1h30m, or minutes)")
	cmd.Flags().StringVarP(&description, "description", "d", "", "Task description")
	cmd.Flags().StringVar(&priorityRaw, "priority", "", "Task priority (none|low|medium|high|urgent or 0..4)")
	cmd.Flags().StringVarP(&statusRaw, "status", "s", "", "Initial status (backlog|todo|in_progress|done|canceled)")

	return cmd
}
