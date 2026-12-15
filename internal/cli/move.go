package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

func newMoveCmd(rt *appRuntime) *cobra.Command {
	var (
		projectKey  string
		statusRaw   string
		cycleRaw    string
		priorityRaw string
	)

	cmd := &cobra.Command{
		Use:   "move <code|id>... [status]",
		Short: "Move one or more tasks to another project, status, priority, and/or cycle",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			refs := args
			effectiveStatus := strings.TrimSpace(statusRaw)
			if len(args) == 2 {
				if parsed, err := domain.ParseTaskStatus(args[1]); err == nil {
					if effectiveStatus != "" {
						return fmt.Errorf("%w: specify status either as argument or --status flag, not both", domain.ErrInvalidInput)
					}
					refs = args[:1]
					effectiveStatus = string(parsed)
				}
			}

			var statusPtr *domain.TaskStatus
			if effectiveStatus != "" {
				parsed, err := domain.ParseTaskStatus(effectiveStatus)
				if err != nil {
					return err
				}
				statusPtr = &parsed
			}

			var priorityPtr *domain.Priority
			if strings.TrimSpace(priorityRaw) != "" {
				parsed, err := domain.ParsePriority(priorityRaw)
				if err != nil {
					return err
				}
				priorityPtr = &parsed
			}

			if strings.TrimSpace(projectKey) == "" && statusPtr == nil && priorityPtr == nil && strings.TrimSpace(cycleRaw) == "" {
				return fmt.Errorf("%w: specify --project, target status, --priority, or --cycle (active|<id>|none)", domain.ErrInvalidInput)
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycleID, clearCycle, err := parseCycleTarget(cmd.Context(), svcs, cycleRaw)
			if err != nil {
				return err
			}

			moved, err := svcs.task.BatchUpdate(cmd.Context(), service.BatchUpdateInput{
				Refs:       refs,
				ProjectKey: projectKey,
				Status:     statusPtr,
				Priority:   priorityPtr,
				CycleID:    cycleID,
				ClearCycle: clearCycle,
			})
			if err != nil {
				return err
			}

			normProject := domain.NormalizeProjectKey(projectKey)
			for _, updated := range moved {
				cycleDesc := "none"
				if updated.CycleID != nil {
					cycleDesc = fmt.Sprintf("%d", *updated.CycleID)
				}
				if normProject != "" {
					if _, err := fmt.Fprintf(
						cmd.OutOrStdout(),
						"Moved %s: status=%s, cycle=%s, project=%s\n",
						updated.Code,
						updated.Status,
						cycleDesc,
						normProject,
					); err != nil {
						return err
					}
					continue
				}
				if _, err := fmt.Fprintf(
					cmd.OutOrStdout(),
					"Moved %s: status=%s, cycle=%s\n",
					updated.Code,
					updated.Status,
					cycleDesc,
				); err != nil {
					return err
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Target project key (reassigns task code)")
	cmd.Flags().StringVarP(&statusRaw, "status", "s", "", "Target status (backlog|todo|in_progress|done|canceled)")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Target cycle (active|<id>|none)")
	cmd.Flags().StringVar(&priorityRaw, "priority", "", "Target priority (none|low|medium|high|urgent or 0..4)")
	return cmd
}

func parseCycleTarget(ctx context.Context, svcs runtimeServices, raw string) (cycleID *int64, clearCycle bool, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false, nil
	}
	switch strings.ToLower(trimmed) {
	case "active":
		activeCycle, err := svcs.cycle.GetActive(ctx)
		if err != nil {
			return nil, false, err
		}
		id := activeCycle.ID
		return &id, false, nil
	case "none":
		return nil, true, nil
	default:
		id, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil || id <= 0 {
			return nil, false, fmt.Errorf("%w: invalid --cycle target %q (use active, none, or cycle id)", domain.ErrInvalidInput, raw)
		}
		return &id, false, nil
	}
}
