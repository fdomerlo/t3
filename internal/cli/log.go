package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

func newLogCmd(rt *appRuntime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "log",
		Short: "Log manual time entries",
	}

	cmd.AddCommand(newLogAddCmd(rt))
	return cmd
}

func newLogAddCmd(rt *appRuntime) *cobra.Command {
	var (
		durationRaw string
		note        string
	)

	cmd := &cobra.Command{
		Use:   "add <code|id>",
		Short: "Add a manual past time entry for a task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(durationRaw) == "" {
				return fmt.Errorf("%w: --duration is required (e.g. 45m, 1h30m)", domain.ErrInvalidInput)
			}
			dur, err := time.ParseDuration(strings.TrimSpace(durationRaw))
			if err != nil || dur <= 0 {
				return fmt.Errorf("%w: invalid --duration %q (use positive duration like 45m or 1h30m)", domain.ErrInvalidInput, durationRaw)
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

			entry, err := svcs.timer.CreateManualTimeEntry(cmd.Context(), task.Code, dur, note)
			if err != nil {
				return err
			}

			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Logged %s [%s] (entry #%d)\n",
				task.Code,
				FormatDurationHMS(entry.Duration(time.Time{})),
				entry.ID,
			)
			return err
		},
	}

	cmd.Flags().StringVar(&durationRaw, "duration", "", "Duration to log (e.g. 45m, 1h30m)")
	cmd.Flags().StringVarP(&note, "note", "n", "", "Optional note for the time entry")
	return cmd
}
