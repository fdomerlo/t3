package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

func newBudgetCmd(rt *appRuntime) *cobra.Command {
	var (
		projectKey string
		cycleRaw   string
		asJSON     bool
	)

	cmd := &cobra.Command{
		Use:   "budget",
		Short: "Inspect and configure time budgets and burn-down by project/cycle",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			if strings.TrimSpace(projectKey) != "" || strings.TrimSpace(cycleRaw) != "" {
				cycleID, err := resolveBudgetCycleID(cmd.Context(), svcs, cycleRaw)
				if err != nil {
					return err
				}
				sum, err := svcs.budget.Summary(cmd.Context(), service.BudgetScopeInput{
					ProjectKey: projectKey,
					CycleID:    cycleID,
				}, rt.location)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd.OutOrStdout(), toJSONBudgetSummary(sum))
				}
				return writeBudgetSummaryTable(cmd.OutOrStdout(), sum)
			}

			items, err := svcs.budget.List(cmd.Context(), rt.location)
			if err != nil {
				return err
			}
			if asJSON {
				out := make([]jsonBudgetSummary, 0, len(items))
				for _, item := range items {
					out = append(out, toJSONBudgetSummary(item))
				}
				return writeJSON(cmd.OutOrStdout(), out)
			}
			return writeBudgetListTable(cmd.OutOrStdout(), items)
		},
	}

	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Filter/show budget for project key")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Filter/show budget for cycle (active|<id>)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output budget data as JSON")

	cmd.AddCommand(
		newBudgetShowCmd(rt),
		newBudgetListCmd(rt),
		newBudgetSetCmd(rt),
		newBudgetDeleteCmd(rt),
	)
	return cmd
}

func newBudgetShowCmd(rt *appRuntime) *cobra.Command {
	var (
		projectKey string
		cycleRaw   string
		asJSON     bool
	)

	cmd := &cobra.Command{
		Use:   "show",
		Short: "Show budget summary and burn-down for a project and/or cycle",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycleID, err := resolveBudgetCycleID(cmd.Context(), svcs, cycleRaw)
			if err != nil {
				return err
			}
			sum, err := svcs.budget.Summary(cmd.Context(), service.BudgetScopeInput{
				ProjectKey: projectKey,
				CycleID:    cycleID,
			}, rt.location)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), toJSONBudgetSummary(sum))
			}
			return writeBudgetSummaryTable(cmd.OutOrStdout(), sum)
		},
	}

	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Project key")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Cycle (active|<id>)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output summary as JSON")
	return cmd
}

func newBudgetListCmd(rt *appRuntime) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all configured time budgets",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			items, err := svcs.budget.List(cmd.Context(), rt.location)
			if err != nil {
				return err
			}
			if asJSON {
				out := make([]jsonBudgetSummary, 0, len(items))
				for _, item := range items {
					out = append(out, toJSONBudgetSummary(item))
				}
				return writeJSON(cmd.OutOrStdout(), out)
			}
			return writeBudgetListTable(cmd.OutOrStdout(), items)
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output budgets as JSON")
	return cmd
}

func newBudgetSetCmd(rt *appRuntime) *cobra.Command {
	var (
		projectKey string
		cycleRaw   string
		asJSON     bool
	)

	cmd := &cobra.Command{
		Use:   "set <duration>",
		Short: "Set time budget target for a project and/or cycle (e.g. 10h, 90m, or 0 to clear)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			mins, err := parseGoalDurationFlag(args[0])
			if err != nil {
				return err
			}
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycleID, err := resolveBudgetCycleID(cmd.Context(), svcs, cycleRaw)
			if err != nil {
				return err
			}
			sum, err := svcs.budget.Set(cmd.Context(), service.SetBudgetInput{
				ProjectKey:    projectKey,
				CycleID:       cycleID,
				TargetMinutes: mins,
			})
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), toJSONBudgetSummary(sum))
			}
			if !sum.HasTarget {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "Cleared budget for %s\n", sum.ScopeLabel)
				return err
			}
			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Set budget for %s: %s (tracked %s, %.1f%%)\n",
				sum.ScopeLabel,
				FormatEstimate(sum.TargetMinutes),
				FormatDurationHMS(sum.Tracked),
				sum.PercentUsed,
			)
			return err
		},
	}

	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Project key")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Cycle (active|<id>)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output updated budget as JSON")
	return cmd
}

func newBudgetDeleteCmd(rt *appRuntime) *cobra.Command {
	var (
		projectKey string
		cycleRaw   string
	)

	cmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete configured time budget for a project and/or cycle",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycleID, err := resolveBudgetCycleID(cmd.Context(), svcs, cycleRaw)
			if err != nil {
				return err
			}
			if err := svcs.budget.Delete(cmd.Context(), service.BudgetScopeInput{
				ProjectKey: projectKey,
				CycleID:    cycleID,
			}); err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "Budget deleted.")
			return err
		},
	}

	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Project key")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Cycle (active|<id>)")
	return cmd
}

func resolveBudgetCycleID(ctx context.Context, svcs runtimeServices, cycleRaw string) (*int64, error) {
	c := strings.TrimSpace(cycleRaw)
	if c == "" {
		return nil, nil
	}
	if strings.EqualFold(c, "active") {
		active, err := svcs.cycle.GetActive(ctx)
		if err != nil {
			return nil, err
		}
		id := active.ID
		return &id, nil
	}
	id, err := strconv.ParseInt(c, 10, 64)
	if err != nil || id <= 0 {
		return nil, fmt.Errorf("%w: invalid --cycle filter %q (use active or cycle id)", domain.ErrInvalidInput, cycleRaw)
	}
	return &id, nil
}

type jsonBurnDownPoint struct {
	Date             string   `json:"date"`
	DayIndex         int      `json:"day_index"`
	IdealMinutes     float64  `json:"ideal_minutes"`
	ActualTrackedMin float64  `json:"actual_tracked_minutes"`
	RemainingMinutes *float64 `json:"remaining_minutes,omitempty"`
	IsFuture         bool     `json:"is_future"`
}

type jsonBudgetSummary struct {
	ScopeLabel           string              `json:"scope"`
	ProjectKey           string              `json:"project_key,omitempty"`
	ProjectName          string              `json:"project_name,omitempty"`
	CycleID              *int64              `json:"cycle_id,omitempty"`
	CycleName            string              `json:"cycle_name,omitempty"`
	CycleStatus          string              `json:"cycle_status,omitempty"`
	HasTarget            bool                `json:"has_target"`
	TargetMinutes        int                 `json:"target_minutes"`
	EstimatedMinutes     int                 `json:"estimated_minutes"`
	TrackedSeconds       int64               `json:"tracked_seconds"`
	TrackedHMS           string              `json:"tracked_hms"`
	RemainingSeconds     int64               `json:"remaining_seconds"`
	PercentUsed          float64             `json:"percent_used"`
	EstimatedPercent     float64             `json:"estimated_percent"`
	OverBudget           bool                `json:"over_budget"`
	OverEstimate         bool                `json:"over_estimate"`
	TaskCount            int                 `json:"task_count"`
	EstimatedTaskCount   int                 `json:"estimated_task_count"`
	UnestimatedTaskCount int                 `json:"unestimated_task_count"`
	CompletedTaskCount   int                 `json:"completed_task_count"`
	BurnDownSource       string              `json:"burndown_source,omitempty"`
	BurnDownBaselineMin  int                 `json:"burndown_baseline_minutes,omitempty"`
	BurnDown             []jsonBurnDownPoint `json:"burndown,omitempty"`
}

func toJSONBudgetSummary(sum service.BudgetSummary) jsonBudgetSummary {
	out := jsonBudgetSummary{
		ScopeLabel:           sum.ScopeLabel,
		ProjectKey:           sum.ProjectKey,
		ProjectName:          sum.ProjectName,
		HasTarget:            sum.HasTarget,
		TargetMinutes:        sum.TargetMinutes,
		EstimatedMinutes:     sum.EstimatedMinutes,
		TrackedSeconds:       int64(sum.Tracked / time.Second),
		TrackedHMS:           FormatDurationHMS(sum.Tracked),
		RemainingSeconds:     int64(sum.Remaining / time.Second),
		PercentUsed:          sum.PercentUsed,
		EstimatedPercent:     sum.EstimatedPercent,
		OverBudget:           sum.OverBudget,
		OverEstimate:         sum.OverEstimate,
		TaskCount:            sum.TaskCount,
		EstimatedTaskCount:   sum.EstimatedTaskCount,
		UnestimatedTaskCount: sum.UnestimatedTaskCount,
		CompletedTaskCount:   sum.CompletedTaskCount,
		BurnDownSource:       sum.BurnDownSource,
		BurnDownBaselineMin:  sum.BurnDownBaselineMin,
	}
	if sum.Cycle != nil {
		id := sum.Cycle.ID
		out.CycleID = &id
		out.CycleName = sum.Cycle.Name
		out.CycleStatus = string(sum.Cycle.Status)
	}
	if len(sum.BurnDown) > 0 {
		out.BurnDown = make([]jsonBurnDownPoint, 0, len(sum.BurnDown))
		for _, pt := range sum.BurnDown {
			out.BurnDown = append(out.BurnDown, jsonBurnDownPoint{
				Date:             pt.Date,
				DayIndex:         pt.DayIndex,
				IdealMinutes:     pt.IdealMinutes,
				ActualTrackedMin: pt.ActualTrackedMin,
				RemainingMinutes: pt.RemainingMinutes,
				IsFuture:         pt.IsFuture,
			})
		}
	}
	return out
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func writeBudgetListTable(w io.Writer, items []service.BudgetSummary) error {
	if len(items) == 0 {
		_, err := fmt.Fprintln(w, "No time budgets configured. Use: t3 budget set <duration> -p <PROJECT> [--cycle active|<id>]")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SCOPE\tTARGET\tESTIMATED\tTRACKED\tUSED\tREMAINING")
	for _, b := range items {
		rem := FormatDurationHMS(b.Remaining)
		if b.OverBudget {
			rem = "-" + FormatDurationHMS(-b.Remaining) + " [over]"
		}
		_, _ = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%.1f%%\t%s\n",
			b.ScopeLabel,
			FormatEstimate(b.TargetMinutes),
			FormatEstimate(b.EstimatedMinutes),
			FormatDurationHMS(b.Tracked),
			b.PercentUsed,
			rem,
		)
	}
	return tw.Flush()
}

func writeBudgetSummaryTable(w io.Writer, sum service.BudgetSummary) error {
	targetStr := "not set"
	if sum.HasTarget {
		targetStr = fmt.Sprintf("%s (%.1f%% used)", FormatEstimate(sum.TargetMinutes), sum.PercentUsed)
		if sum.OverBudget {
			targetStr += " [over budget]"
		}
	}
	estStr := FormatEstimate(sum.EstimatedMinutes)
	if sum.EstimatedMinutes > 0 {
		estStr = fmt.Sprintf("%s (%.1f%% tracked)", estStr, sum.EstimatedPercent)
	}

	if _, err := fmt.Fprintf(
		w,
		"Budget (%s)\n  Target   : %s\n  Estimated: %s (%d/%d tasks estimated)\n  Tracked  : %s\n",
		sum.ScopeLabel,
		targetStr,
		estStr,
		sum.EstimatedTaskCount,
		sum.TaskCount,
		FormatDurationHMS(sum.Tracked),
	); err != nil {
		return err
	}
	if sum.HasTarget {
		rem := FormatDurationHMS(sum.Remaining)
		if sum.OverBudget {
			rem = "-" + FormatDurationHMS(-sum.Remaining)
		}
		if _, err := fmt.Fprintf(w, "  Remaining: %s\n", rem); err != nil {
			return err
		}
	}

	if len(sum.BurnDown) > 0 {
		_, _ = fmt.Fprintf(w, "\nBURN-DOWN (baseline: %s = %s)\n", sum.BurnDownSource, FormatEstimate(sum.BurnDownBaselineMin))
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "DAY\tDATE\tIDEAL(m)\tTRACKED(m)\tREMAINING(m)")
		for _, pt := range sum.BurnDown {
			remStr := "-"
			if pt.RemainingMinutes != nil {
				remStr = fmt.Sprintf("%.1f", *pt.RemainingMinutes)
			}
			_, _ = fmt.Fprintf(tw, "%d\t%s\t%.1f\t%.1f\t%s\n", pt.DayIndex, pt.Date, pt.IdealMinutes, pt.ActualTrackedMin, remStr)
		}
		return tw.Flush()
	}
	return nil
}
