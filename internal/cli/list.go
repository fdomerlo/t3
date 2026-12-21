package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

type jsonChecklistProgress struct {
	Total int `json:"total"`
	Done  int `json:"done"`
}

type jsonTaskListItem struct {
	ID              int64                  `json:"id"`
	Code            string                 `json:"code"`
	ProjectKey      string                 `json:"project_key"`
	CycleID         *int64                 `json:"cycle_id"`
	Title           string                 `json:"title"`
	Status          string                 `json:"status"`
	Priority        string                 `json:"priority"`
	EstimateMinutes int                    `json:"estimate_minutes"`
	DueDate         *string                `json:"due_date,omitempty"`
	Recurrence      string                 `json:"recurrence,omitempty"`
	Labels          []string               `json:"labels,omitempty"`
	Checklist       *jsonChecklistProgress `json:"checklist,omitempty"`
	IsBlocked       bool                   `json:"is_blocked"`
	BlockedByCount  int                    `json:"blocked_by_count"`
	TrackedSeconds  int64                  `json:"tracked_seconds"`
}

func newListCmd(rt *appRuntime) *cobra.Command {
	var (
		statusRaw  string
		projectKey string
		cycleRaw   string
		dueRaw     string
		labelRaw   string
		asJSON     bool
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
				Label:      labelRaw,
			}

			cycleID, onlyNoCycle, err := svcs.cycle.ResolveFilter(cmd.Context(), cycleRaw)
			if err != nil {
				return err
			}
			filter.CycleID = cycleID
			filter.OnlyNoCycle = onlyNoCycle
			due, err := dueRangeFlag(dueRaw, rt)
			if err != nil {
				return err
			}
			filter.DueFrom = due.From
			filter.DueTo = due.To
			filter.OnlyOpen = due.OnlyOpen

			tasks, err := svcs.task.ListTasks(cmd.Context(), filter)
			if err != nil {
				return err
			}

			if asJSON {
				projects, err := svcs.project.List(cmd.Context())
				if err != nil {
					return err
				}
				projectKeys := make(map[int64]string, len(projects))
				for _, p := range projects {
					projectKeys[p.ID] = p.Key
				}

				durations, err := svcs.timer.TotalDurations(cmd.Context())
				if err != nil {
					return err
				}

				var relSummary map[int64]service.TaskRelationSummary
				if svcs.relation != nil {
					relSummary, err = svcs.relation.SummaryByTask(cmd.Context())
					if err != nil {
						return err
					}
				}

				return writeListJSON(cmd.OutOrStdout(), tasks, projectKeys, durations, relSummary)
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
			_, _ = fmt.Fprintln(tw, "CODE\tSTATUS\tPRIORITY\tEST\tDUE\tLABELS\tCYCLE\tTITLE")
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
					"%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
					t.Code,
					t.Status,
					t.Priority.String(),
					FormatEstimate(t.EstimateMinutes),
					formatDueLabel(t.DueDate),
					formatLabels(t.Labels),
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
	cmd.Flags().StringVar(&dueRaw, "due", "", "Filter by due date (today|upcoming|overdue|YYYY-MM-DD)")
	cmd.Flags().StringVarP(&labelRaw, "label", "l", "", "Filter by label")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output tasks as JSON")

	return cmd
}

func writeListJSON(w io.Writer, tasks []domain.Task, projectKeys map[int64]string, durations map[int64]time.Duration, relSummary map[int64]service.TaskRelationSummary) error {
	items := make([]jsonTaskListItem, 0, len(tasks))
	for _, t := range tasks {
		d := durations[t.ID]
		if d < 0 {
			d = 0
		}
		var due *string
		if t.DueDate != nil {
			formatted := domain.FormatDueDate(t.DueDate)
			due = &formatted
		}
		var checklist *jsonChecklistProgress
		if t.Checklist.Total > 0 {
			checklist = &jsonChecklistProgress{
				Total: t.Checklist.Total,
				Done:  t.Checklist.Done,
			}
		}
		rel := relSummary[t.ID]
		items = append(items, jsonTaskListItem{
			ID:              t.ID,
			Code:            t.Code,
			ProjectKey:      projectKeys[t.ProjectID],
			CycleID:         t.CycleID,
			Title:           t.Title,
			Status:          string(t.Status),
			Priority:        t.Priority.String(),
			EstimateMinutes: t.EstimateMinutes,
			DueDate:         due,
			Recurrence:      t.Recurrence,
			Labels:          t.Labels,
			Checklist:       checklist,
			IsBlocked:       rel.OpenBlockedBy > 0,
			BlockedByCount:  rel.OpenBlockedBy,
			TrackedSeconds:  int64(d / time.Second),
		})
	}
	return writeJSON(w, items)
}
