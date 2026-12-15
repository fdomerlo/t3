package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

func newGoalCmd(rt *appRuntime) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "goal",
		Short: "Inspect and configure daily/weekly focus goals and break reminders",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			prog, err := svcs.goal.Progress(cmd.Context(), rt.location)
			if err != nil {
				return err
			}

			if asJSON {
				payload := struct {
					DailyGoalMinutes   int     `json:"daily_goal_minutes"`
					DailyTrackedSec    int64   `json:"daily_tracked_seconds"`
					DailyPercent       float64 `json:"daily_percent"`
					DailyMet           bool    `json:"daily_met"`
					WeeklyGoalMinutes  int     `json:"weekly_goal_minutes"`
					WeeklyTrackedSec   int64   `json:"weekly_tracked_seconds"`
					WeeklyPercent      float64 `json:"weekly_percent"`
					WeeklyMet          bool    `json:"weekly_met"`
					BreakEveryMinutes  int     `json:"break_every_minutes"`
				}{
					DailyGoalMinutes:  prog.Settings.DailyGoalMinutes,
					DailyTrackedSec:   int64(prog.TodayTracked / time.Second),
					DailyPercent:      prog.DailyPercent,
					DailyMet:          prog.DailyMet,
					WeeklyGoalMinutes: prog.Settings.WeeklyGoalMinutes,
					WeeklyTrackedSec:  int64(prog.WeekTracked / time.Second),
					WeeklyPercent:     prog.WeeklyPercent,
					WeeklyMet:         prog.WeeklyMet,
					BreakEveryMinutes: prog.Settings.BreakEveryMinutes,
				}
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				enc.SetEscapeHTML(false)
				return enc.Encode(payload)
			}

			dailyTarget := "disabled"
			if prog.Settings.DailyGoalMinutes > 0 {
				dailyTarget = fmt.Sprintf("%s (%.0f%%)", FormatEstimate(prog.Settings.DailyGoalMinutes), prog.DailyPercent)
				if prog.DailyMet {
					dailyTarget += " [met]"
				}
			}
			weeklyTarget := "disabled"
			if prog.Settings.WeeklyGoalMinutes > 0 {
				weeklyTarget = fmt.Sprintf("%s (%.0f%%)", FormatEstimate(prog.Settings.WeeklyGoalMinutes), prog.WeeklyPercent)
				if prog.WeeklyMet {
					weeklyTarget += " [met]"
				}
			}
			breakLabel := "disabled"
			if prog.Settings.BreakEveryMinutes > 0 {
				breakLabel = "every " + FormatEstimate(prog.Settings.BreakEveryMinutes)
			}

			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Daily focus : %s / %s\nWeekly focus: %s / %s\nBreak alert : %s\n",
				FormatDurationHMS(prog.TodayTracked),
				dailyTarget,
				FormatDurationHMS(prog.WeekTracked),
				weeklyTarget,
				breakLabel,
			)
			return err
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output focus goals progress as JSON")
	cmd.AddCommand(newGoalSetCmd(rt))
	return cmd
}

func newGoalSetCmd(rt *appRuntime) *cobra.Command {
	var (
		dailyRaw  string
		weeklyRaw string
		breakRaw  string
	)

	cmd := &cobra.Command{
		Use:   "set",
		Short: "Update daily goal, weekly goal, and/or break reminder interval",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			flags := cmd.Flags()
			if !flags.Changed("daily") && !flags.Changed("weekly") && !flags.Changed("break-every") {
				return fmt.Errorf("%w: specify --daily, --weekly, or --break-every", domain.ErrInvalidInput)
			}

			var in service.SetGoalsInput
			if flags.Changed("daily") {
				mins, err := parseGoalDurationFlag(dailyRaw)
				if err != nil {
					return err
				}
				in.DailyGoalMinutes = &mins
			}
			if flags.Changed("weekly") {
				mins, err := parseGoalDurationFlag(weeklyRaw)
				if err != nil {
					return err
				}
				in.WeeklyGoalMinutes = &mins
			}
			if flags.Changed("break-every") {
				mins, err := parseGoalDurationFlag(breakRaw)
				if err != nil {
					return err
				}
				in.BreakEveryMinutes = &mins
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			saved, err := svcs.goal.SetGoals(cmd.Context(), in)
			if err != nil {
				return err
			}

			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Updated focus settings: daily=%s weekly=%s break=%s\n",
				formatGoalSetting(saved.DailyGoalMinutes),
				formatGoalSetting(saved.WeeklyGoalMinutes),
				formatGoalSetting(saved.BreakEveryMinutes),
			)
			return err
		},
	}

	cmd.Flags().StringVar(&dailyRaw, "daily", "", "Daily focus goal (e.g. 4h, 90m, or 0/none to disable)")
	cmd.Flags().StringVar(&weeklyRaw, "weekly", "", "Weekly focus goal (e.g. 20h, 600m, or 0/none to disable)")
	cmd.Flags().StringVar(&breakRaw, "break-every", "", "Break reminder interval (e.g. 50m, 1h, or 0/none to disable)")
	return cmd
}

func parseGoalDurationFlag(raw string) (int, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "" || norm == "0" || norm == "none" || norm == "off" || norm == "clear" {
		return 0, nil
	}
	return ParseEstimateMinutes(raw)
}

func formatGoalSetting(minutes int) string {
	if minutes <= 0 {
		return "off"
	}
	return FormatEstimate(minutes)
}
