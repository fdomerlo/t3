package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

func newEditCmd(rt *appRuntime) *cobra.Command {
	var (
		projectKey  string
		title       string
		description string
		estimateRaw string
		priorityRaw string
		statusRaw   string
		cycleRaw    string
		dueRaw      string
		recurRaw    string
		labelsRaw   string
	)

	cmd := &cobra.Command{
		Use:   "edit <code|id>",
		Short: "Edit an existing task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			flags := cmd.Flags()
			if !flags.Changed("project") &&
				!flags.Changed("title") &&
				!flags.Changed("description") &&
				!flags.Changed("estimate") &&
				!flags.Changed("priority") &&
				!flags.Changed("status") &&
				!flags.Changed("cycle") &&
				!flags.Changed("due") &&
				!flags.Changed("recur") &&
				!flags.Changed("label") {
				return fmt.Errorf("%w: specify at least one field to update", domain.ErrInvalidInput)
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			task, err := svcs.task.GetTask(cmd.Context(), args[0])
			if err != nil {
				return err
			}

			setLabels := flags.Changed("label")
			setRecur := flags.Changed("recur")
			var newLabels []string
			if setLabels {
				newLabels = domain.ParseLabels(labelsRaw)
			}

			// Validate and parse all changed flags before persisting any update.
			newTitle := task.Title
			if flags.Changed("title") {
				newTitle = title
			}
			newDesc := task.Description
			if flags.Changed("description") {
				newDesc = description
			}
			newEst := task.EstimateMinutes
			if flags.Changed("estimate") {
				newEst, err = ParseEstimateMinutes(estimateRaw)
				if err != nil {
					return err
				}
			}
			newDue := task.DueDate
			if flags.Changed("due") {
				newDue, err = parseDueFlag(dueRaw, rt)
				if err != nil {
					return err
				}
			}
			newCycleID := task.CycleID
			if flags.Changed("cycle") {
				cid, clearCycle, cErr := svcs.cycle.ResolveFilter(cmd.Context(), cycleRaw)
				if cErr != nil {
					return cErr
				}
				if clearCycle {
					newCycleID = nil
				} else {
					newCycleID = cid
				}
			}
			var validatedRecur string
			if setRecur {
				validatedRecur, err = domain.ParseRecurrence(recurRaw)
				if err != nil {
					return err
				}
			}
			var nextPrio domain.Priority
			if flags.Changed("priority") {
				nextPrio, err = domain.ParsePriority(priorityRaw)
				if err != nil {
					return err
				}
			}
			var nextStatus domain.TaskStatus
			if flags.Changed("status") {
				nextStatus, err = domain.ParseTaskStatus(strings.TrimSpace(statusRaw))
				if err != nil {
					return err
				}
			}
			var moveProjKey string
			if flags.Changed("project") {
				moveProjKey = domain.NormalizeProjectKey(projectKey)
				if _, err = svcs.project.GetByKey(cmd.Context(), moveProjKey); err != nil {
					return err
				}
			}

			if flags.Changed("title") || flags.Changed("description") || flags.Changed("estimate") || flags.Changed("cycle") || flags.Changed("due") || setRecur || setLabels {
				task, err = svcs.task.UpdateTask(cmd.Context(), service.UpdateTaskInput{
					Ref:             task.Code,
					Title:           newTitle,
					Description:     newDesc,
					EstimateMinutes: newEst,
					CycleID:         newCycleID,
					DueDate:         newDue,
					Recurrence:      validatedRecur,
					SetRecurrence:   setRecur,
					Labels:          newLabels,
					SetLabels:       setLabels,
				})
				if err != nil {
					return err
				}
			}

			if flags.Changed("priority") {
				task, err = svcs.task.UpdateTaskPriority(cmd.Context(), task.Code, nextPrio)
				if err != nil {
					return err
				}
			}

			if flags.Changed("status") {
				task, err = svcs.task.UpdateTaskStatus(cmd.Context(), task.Code, nextStatus)
				if err != nil {
					return err
				}
			}

			if flags.Changed("project") {
				task, err = svcs.task.MoveTask(cmd.Context(), service.MoveTaskInput{
					Ref:        task.Code,
					ProjectKey: moveProjKey,
				})
				if err != nil {
					return err
				}
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Updated %s: %s\n", task.Code, task.Title)
			return err
		},
	}

	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Move task to another project key (reassigns code)")
	cmd.Flags().StringVar(&title, "title", "", "New task title")
	cmd.Flags().StringVarP(&description, "description", "d", "", "New task description")
	cmd.Flags().StringVarP(&estimateRaw, "estimate", "e", "", "New time estimate (e.g. 30m, 1h30m, or 0)")
	cmd.Flags().StringVar(&priorityRaw, "priority", "", "New priority (none|low|medium|high|urgent or 0..4)")
	cmd.Flags().StringVarP(&statusRaw, "status", "s", "", "New status (backlog|todo|in_progress|done|canceled)")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Assign cycle (active|<id>|none)")
	cmd.Flags().StringVar(&dueRaw, "due", "", "New due date (YYYY-MM-DD, today, tomorrow, +7d, -1d, or none)")
	cmd.Flags().StringVar(&recurRaw, "recur", "", "Recurrence rule (daily|weekdays|weekly|monthly|Nd|Nw|Nm or none)")
	cmd.Flags().StringVarP(&labelsRaw, "label", "l", "", "Replace labels (comma-separated; empty clears)")

	return cmd
}
