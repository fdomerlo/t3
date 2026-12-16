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
		dueRaw      string
		recurRaw    string
		labelsRaw   string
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

			var status domain.TaskStatus
			if strings.TrimSpace(statusRaw) != "" {
				status, err = domain.ParseTaskStatus(statusRaw)
				if err != nil {
					return err
				}
			}

			dueDate, err := parseDueFlag(dueRaw, rt)
			if err != nil {
				return err
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			title := strings.Join(args, " ")
			task, err := svcs.task.CreateTask(cmd.Context(), service.CreateTaskInput{
				ProjectKey:      projectKey,
				Title:           title,
				Description:     description,
				Status:          status,
				Priority:        priority,
				EstimateMinutes: estMinutes,
				DueDate:         dueDate,
				Recurrence:      recurRaw,
				Labels:          domain.ParseLabels(labelsRaw),
			})
			if err != nil {
				return err
			}

			details := make([]string, 0, 2)
			if task.DueDate != nil {
				details = append(details, "due: "+domain.FormatDueDate(task.DueDate))
			}
			if task.Recurrence != "" {
				details = append(details, "recur: "+task.Recurrence)
			}
			if task.EstimateMinutes > 0 {
				details = append(details, "est: "+FormatEstimate(task.EstimateMinutes))
			}
			if len(details) > 0 {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created %s: %s (%s)\n", task.Code, task.Title, strings.Join(details, ", "))
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created %s: %s\n", task.Code, task.Title)
			return err
		},
	}

	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Project key (defaults to INBOX)")
	cmd.Flags().StringVarP(&estimateRaw, "estimate", "e", "", "Time estimate (e.g. 30m, 1h30m, or minutes)")
	cmd.Flags().StringVarP(&description, "description", "d", "", "Task description")
	cmd.Flags().StringVar(&priorityRaw, "priority", "", "Task priority (none|low|medium|high|urgent or 0..4)")
	cmd.Flags().StringVarP(&statusRaw, "status", "s", "", "Initial status (backlog|todo|in_progress|done|canceled)")
	cmd.Flags().StringVar(&dueRaw, "due", "", "Due date (YYYY-MM-DD, today, tomorrow, +7d, -1d, or none)")
	cmd.Flags().StringVar(&recurRaw, "recur", "", "Recurrence rule (daily|weekdays|weekly|monthly|Nd|Nw|Nm)")
	cmd.Flags().StringVarP(&labelsRaw, "label", "l", "", "Comma-separated labels (created on demand)")

	return cmd
}
