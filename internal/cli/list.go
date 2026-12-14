package cli

import (
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

func newListCmd(rt *appRuntime) *cobra.Command {
	var (
		statusRaw  string
		projectKey string
		cycleRaw   string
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

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			filter := domain.TaskFilter{
				ProjectKey: projectKey,
				Status:     statusPtr,
			}

			if c := strings.TrimSpace(cycleRaw); c != "" {
				switch strings.ToLower(c) {
				case "active":
					activeCycle, err := svcs.cycle.GetActive(cmd.Context())
					if err != nil {
						return err
					}
					id := activeCycle.ID
					filter.CycleID = &id
				case "none":
					filter.OnlyNoCycle = true
				default:
					id, err := strconv.ParseInt(c, 10, 64)
					if err != nil || id <= 0 {
						return fmt.Errorf("%w: invalid --cycle filter %q (use active, none, or cycle id)", domain.ErrInvalidInput, cycleRaw)
					}
					filter.CycleID = &id
				}
			}

			tasks, err := svcs.task.ListTasks(cmd.Context(), filter)
			if err != nil {
				return err
			}

			if len(tasks) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "No tasks found.")
				return err
			}

			cycles, err := svcs.cycle.List(cmd.Context())
			if err != nil {
				return err
			}
			cycleNames := make(map[int64]string, len(cycles))
			for _, cy := range cycles {
				cycleNames[cy.ID] = cy.Name
			}

			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 2, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "CODE\tSTATUS\tPRIORITY\tEST\tCYCLE\tTITLE")
			for _, t := range tasks {
				cycleLabel := "-"
				if t.CycleID != nil {
					if name, ok := cycleNames[*t.CycleID]; ok {
						cycleLabel = name
					} else {
						cycleLabel = fmt.Sprintf("#%d", *t.CycleID)
					}
				}
				_, _ = fmt.Fprintf(
					tw,
					"%s\t%s\t%s\t%s\t%s\t%s\n",
					t.Code,
					t.Status,
					t.Priority.String(),
					FormatEstimate(t.EstimateMinutes),
					cycleLabel,
					t.Title,
				)
			}
			return tw.Flush()
		},
	}

	cmd.Flags().StringVarP(&statusRaw, "status", "s", "", "Filter by status (backlog|todo|in_progress|done|canceled)")
	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Filter by project key")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Filter by cycle (active|<id>|none)")

	return cmd
}
