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
		statusRaw string
		cycleRaw  string
	)

	cmd := &cobra.Command{
		Use:   "move <code|id> [status]",
		Short: "Move a task to another status and/or cycle",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref := args[0]
			effectiveStatus := strings.TrimSpace(statusRaw)
			if len(args) == 2 {
				if effectiveStatus != "" {
					return fmt.Errorf("%w: specify status either as argument or --status flag, not both", domain.ErrInvalidInput)
				}
				effectiveStatus = strings.TrimSpace(args[1])
			}

			var statusPtr *domain.TaskStatus
			if effectiveStatus != "" {
				parsed, err := domain.ParseTaskStatus(effectiveStatus)
				if err != nil {
					return err
				}
				statusPtr = &parsed
			}

			if statusPtr == nil && strings.TrimSpace(cycleRaw) == "" {
				return fmt.Errorf("%w: specify a target status or --cycle (active|<id>|none)", domain.ErrInvalidInput)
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

			updated, err := svcs.task.MoveTask(cmd.Context(), service.MoveTaskInput{
				Ref:        ref,
				Status:     statusPtr,
				CycleID:    cycleID,
				ClearCycle: clearCycle,
			})
			if err != nil {
				return err
			}

			cycleDesc := "none"
			if updated.CycleID != nil {
				cycleDesc = fmt.Sprintf("%d", *updated.CycleID)
			}
			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Moved %s: status=%s, cycle=%s\n",
				updated.Code,
				updated.Status,
				cycleDesc,
			)
			return err
		},
	}

	cmd.Flags().StringVarP(&statusRaw, "status", "s", "", "Target status (backlog|todo|in_progress|done|canceled)")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Target cycle (active|<id>|none)")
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
