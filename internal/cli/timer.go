package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
)

func newStartCmd(rt *appRuntime) *cobra.Command {
	var note string

	cmd := &cobra.Command{
		Use:   "start <code|id>",
		Short: "Start timer on a task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, timerSvc, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			outcome, err := timerSvc.StartTimer(cmd.Context(), args[0], note)
			if err != nil {
				return err
			}

			if outcome.PreviousEntry != nil {
				_, err = fmt.Fprintf(
					cmd.OutOrStdout(),
					"Started %s: %s (previous timer closed)\n",
					outcome.Task.Code,
					outcome.Task.Title,
				)
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Started %s: %s\n", outcome.Task.Code, outcome.Task.Title)
			return err
		},
	}

	cmd.Flags().StringVarP(&note, "note", "n", "", "Optional note for the time entry")
	return cmd
}

func newStopCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the active timer",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, timerSvc, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			stopped, err := timerSvc.StopTimer(cmd.Context())
			if err != nil {
				return err
			}

			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Stopped %s [%s]\n",
				stopped.Task.Code,
				FormatDurationHMS(stopped.Entry.Duration(time.Time{})),
			)
			return err
		},
	}
}

func newStatusCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show active timer status for scripts and status bars",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, timerSvc, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			status, err := timerSvc.Status(cmd.Context())
			if err != nil {
				return err
			}

			if !status.Active || status.Task == nil {
				_, err = fmt.Fprintln(cmd.OutOrStdout(), "idle")
				return err
			}

			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"%s [%s]\n",
				status.Task.Code,
				FormatDurationHMS(status.Elapsed),
			)
			return err
		},
	}
}
