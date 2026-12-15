package cli

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

func newStartCmd(rt *appRuntime) *cobra.Command {
	var note string

	cmd := &cobra.Command{
		Use:   "start <code|id>",
		Short: "Start timer on a task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			outcome, err := svcs.timer.StartTimer(cmd.Context(), args[0], note)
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

func newResumeCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "resume",
		Short: "Resume the timer on the most recently used task",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			outcome, err := svcs.timer.ResumeLast(cmd.Context())
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Resumed %s: %s\n", outcome.Task.Code, outcome.Task.Title)
			return err
		},
	}
}

func newStopCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the active timer",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			stopped, err := svcs.timer.StopTimer(cmd.Context())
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

type statusJSONPayload struct {
	Active           bool   `json:"active"`
	TaskCode         string `json:"task_code"`
	TaskTitle        string `json:"task_title"`
	ProjectKey       string `json:"project_key"`
	ElapsedSeconds   int64  `json:"elapsed_seconds"`
	ElapsedFormatted string `json:"elapsed_formatted"`
	Overdue          bool   `json:"overdue"`
	BreakDue         bool   `json:"break_due,omitempty"`
	DailyGoalMinutes int    `json:"daily_goal_minutes,omitempty"`
	DailyTrackedSec  int64  `json:"daily_tracked_seconds,omitempty"`
	DailyGoalMet     bool   `json:"daily_goal_met,omitempty"`
	PendingCount     int    `json:"pending_count"`
}

func newStatusCmd(rt *appRuntime) *cobra.Command {
	var (
		asJSON    bool
		warnAfter time.Duration
	)

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show active timer status for scripts and status bars",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("warn-after") && warnAfter <= 0 {
				return fmt.Errorf("%w: --warn-after must be positive", domain.ErrInvalidInput)
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			status, err := svcs.timer.Status(cmd.Context())
			if err != nil {
				return err
			}

			if asJSON {
				tasks, err := svcs.task.ListTasks(cmd.Context(), domain.TaskFilter{})
				if err != nil {
					return err
				}
				pendingCount := 0
				for _, t := range tasks {
					if t.Status == domain.StatusTodo || t.Status == domain.StatusInProgress {
						pendingCount++
					}
				}

				payload := statusJSONPayload{
					Active:           false,
					ElapsedFormatted: FormatDurationHMS(0),
					PendingCount:     pendingCount,
				}
				if status.Active && status.Task != nil {
					proj, err := svcs.project.GetByID(cmd.Context(), status.Task.ProjectID)
					if err != nil {
						return err
					}
					elapsed := status.Elapsed
					if elapsed < 0 {
						elapsed = 0
					}
					payload.Active = true
					payload.TaskCode = status.Task.Code
					payload.TaskTitle = status.Task.Title
					payload.ProjectKey = proj.Key
					payload.ElapsedSeconds = int64(elapsed / time.Second)
					payload.ElapsedFormatted = FormatDurationHMS(elapsed)
					payload.Overdue = warnAfter > 0 && elapsed >= warnAfter
				}
				if prog, err := svcs.goal.Progress(cmd.Context(), rt.location); err == nil {
					if prog.Settings.DailyGoalMinutes > 0 {
						payload.DailyGoalMinutes = prog.Settings.DailyGoalMinutes
						payload.DailyTrackedSec = int64(prog.TodayTracked / time.Second)
						payload.DailyGoalMet = prog.DailyMet
					}
					if prog.Settings.BreakEveryMinutes > 0 && status.Active && status.Elapsed >= time.Duration(prog.Settings.BreakEveryMinutes)*time.Minute {
						payload.BreakDue = true
					}
				}

				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetEscapeHTML(false)
				return enc.Encode(payload)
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

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output status as a single-line JSON object")
	cmd.Flags().DurationVar(&warnAfter, "warn-after", 0, "Flag session as overdue when elapsed >= duration (e.g. 50m)")
	return cmd
}
