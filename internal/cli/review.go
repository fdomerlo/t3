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

func newReviewCmd(rt *appRuntime) *cobra.Command {
	var (
		projectKey string
		cycleRaw   string
		asJSON     bool
	)

	cmd := &cobra.Command{
		Use:   "review",
		Short: "Show daily review summary and pending carry-over tasks",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycleID, err := resolveReviewCycleFlag(cmd.Context(), svcs, cycleRaw)
			if err != nil {
				return err
			}

			rev, err := svcs.review.GetDailyReview(cmd.Context(), service.DailyReviewInput{
				ProjectKey: projectKey,
				CycleID:    cycleID,
				Location:   rt.location,
			})
			if err != nil {
				return err
			}

			if asJSON {
				return writeDailyReviewJSON(cmd.OutOrStdout(), rev)
			}
			return writeDailyReviewTable(cmd.OutOrStdout(), rev)
		},
	}

	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Filter by project key")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Filter by cycle (active|<id>)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output daily review as JSON")

	cmd.AddCommand(newReviewCloseCmd(rt))
	return cmd
}

func newReviewCloseCmd(rt *appRuntime) *cobra.Command {
	var (
		carryRefs   []string
		backlogRefs []string
		doneRefs    []string
		keepRefs    []string
		carryAll    bool
		keepTimer   bool
		projectKey  string
		cycleRaw    string
		asJSON      bool
	)

	cmd := &cobra.Command{
		Use:   "close",
		Short: "Close the workday, stop active timer, and carry over pending tasks to tomorrow",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycleID, err := resolveReviewCycleFlag(cmd.Context(), svcs, cycleRaw)
			if err != nil {
				return err
			}

			var decisions []service.TaskCloseDecision
			for _, ref := range carryRefs {
				decisions = append(decisions, service.TaskCloseDecision{Ref: ref, Action: service.ActionCarryOver})
			}
			for _, ref := range backlogRefs {
				decisions = append(decisions, service.TaskCloseDecision{Ref: ref, Action: service.ActionBacklog})
			}
			for _, ref := range doneRefs {
				decisions = append(decisions, service.TaskCloseDecision{Ref: ref, Action: service.ActionDone})
			}
			for _, ref := range keepRefs {
				decisions = append(decisions, service.TaskCloseDecision{Ref: ref, Action: service.ActionKeep})
			}

			flags := cmd.Flags()
			effectiveCarryAll := carryAll
			if !flags.Changed("carry-all") && len(decisions) == 0 {
				effectiveCarryAll = true
			}

			outcome, err := svcs.review.CloseDay(cmd.Context(), service.CloseDayInput{
				Decisions:       decisions,
				CarryAllPending: effectiveCarryAll,
				StopActiveTimer: !keepTimer,
				ProjectKey:      projectKey,
				CycleID:         cycleID,
				Location:        rt.location,
			})
			if err != nil {
				return err
			}

			if asJSON {
				return writeCloseDayJSON(cmd.OutOrStdout(), outcome)
			}
			return writeCloseDayOutput(cmd.OutOrStdout(), outcome)
		},
	}

	cmd.Flags().StringSliceVar(&carryRefs, "carry", nil, "Task codes/IDs to carry over to tomorrow (todo)")
	cmd.Flags().StringSliceVar(&backlogRefs, "backlog", nil, "Task codes/IDs to defer back to backlog")
	cmd.Flags().StringSliceVar(&doneRefs, "done", nil, "Task codes/IDs to mark as done")
	cmd.Flags().StringSliceVar(&keepRefs, "keep", nil, "Task codes/IDs to keep unchanged")
	cmd.Flags().BoolVar(&carryAll, "carry-all", false, "Carry over all remaining pending (todo/in_progress) tasks (default true when no per-task flags are given)")
	cmd.Flags().BoolVar(&keepTimer, "keep-timer", false, "Do not stop active running timer during day close")
	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Filter by project key")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Filter by cycle (active|<id>)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output close-day result as JSON")

	return cmd
}

func resolveReviewCycleFlag(ctx context.Context, svcs runtimeServices, cycleRaw string) (*int64, error) {
	c := strings.TrimSpace(cycleRaw)
	if c == "" {
		return nil, nil
	}
	if strings.EqualFold(c, "active") {
		activeCycle, err := svcs.cycle.GetActive(ctx)
		if err != nil {
			return nil, err
		}
		id := activeCycle.ID
		return &id, nil
	}
	id, err := strconv.ParseInt(c, 10, 64)
	if err != nil || id <= 0 {
		return nil, fmt.Errorf("%w: invalid --cycle filter %q (use active or cycle id)", domain.ErrInvalidInput, cycleRaw)
	}
	return &id, nil
}

type jsonPendingReviewItem struct {
	Code         string `json:"code"`
	Title        string `json:"title"`
	Status       string `json:"status"`
	Priority     string `json:"priority"`
	TodaySeconds int64  `json:"today_seconds"`
	TodayHMS     string `json:"today_hms"`
}

type jsonDailyReviewPayload struct {
	Date            string                  `json:"date"`
	Timezone        string                  `json:"timezone"`
	TotalSeconds    int64                   `json:"total_seconds"`
	TotalHMS        string                  `json:"total_hms"`
	CompletedCount  int                     `json:"completed_count"`
	PendingCount    int                     `json:"pending_count"`
	ActiveTimerTask string                  `json:"active_timer_task,omitempty"`
	ByProject       []jsonProjectReportItem `json:"by_project"`
	CompletedTasks  []jsonCompletedTaskItem `json:"completed_tasks"`
	PendingTasks    []jsonPendingReviewItem `json:"pending_tasks"`
}

func buildDailyReviewJSONPayload(rev service.DailyReview) jsonDailyReviewPayload {
	loc := rev.Report.Location
	if loc == nil {
		loc = time.Local
	}
	payload := jsonDailyReviewPayload{
		Date:           rev.Report.From.In(loc).Format(time.DateOnly),
		Timezone:       loc.String(),
		TotalSeconds:   int64(rev.Report.TotalDuration / time.Second),
		TotalHMS:       FormatDurationHMS(rev.Report.TotalDuration),
		CompletedCount: len(rev.Report.CompletedTasks),
		PendingCount:   len(rev.PendingTasks),
		ByProject:      make([]jsonProjectReportItem, 0, len(rev.Report.ByProject)),
		CompletedTasks: make([]jsonCompletedTaskItem, 0, len(rev.Report.CompletedTasks)),
		PendingTasks:   make([]jsonPendingReviewItem, 0, len(rev.PendingTasks)),
	}
	if rev.ActiveTimer.Active && rev.ActiveTimer.Task != nil {
		payload.ActiveTimerTask = rev.ActiveTimer.Task.Code
	}
	for _, p := range rev.Report.ByProject {
		payload.ByProject = append(payload.ByProject, jsonProjectReportItem{
			ProjectKey:   p.ProjectKey,
			ProjectName:  p.ProjectName,
			TaskCount:    p.TaskCount,
			TotalSeconds: int64(p.Duration / time.Second),
			DurationHMS:  FormatDurationHMS(p.Duration),
		})
	}
	for _, ct := range rev.Report.CompletedTasks {
		compStr := ""
		if ct.CompletedAt != nil {
			compStr = ct.CompletedAt.In(loc).Format(time.RFC3339)
		}
		payload.CompletedTasks = append(payload.CompletedTasks, jsonCompletedTaskItem{
			Code:        ct.Code,
			Title:       ct.Title,
			CompletedAt: compStr,
		})
	}
	for _, pt := range rev.PendingTasks {
		payload.PendingTasks = append(payload.PendingTasks, jsonPendingReviewItem{
			Code:         pt.Task.Code,
			Title:        pt.Task.Title,
			Status:       string(pt.Task.Status),
			Priority:     pt.Task.Priority.String(),
			TodaySeconds: int64(pt.TodaySpent / time.Second),
			TodayHMS:     FormatDurationHMS(pt.TodaySpent),
		})
	}
	return payload
}

func writeDailyReviewJSON(w io.Writer, rev service.DailyReview) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(buildDailyReviewJSONPayload(rev))
}

func writeDailyReviewTable(w io.Writer, rev service.DailyReview) error {
	loc := rev.Report.Location
	if loc == nil {
		loc = time.Local
	}
	dateStr := rev.Report.From.In(loc).Format(time.DateOnly)
	if _, err := fmt.Fprintf(
		w,
		"Daily Review (%s, %s)  |  Total: %s  |  Completed: %d  |  Pending: %d\n",
		dateStr,
		loc.String(),
		FormatDurationHMS(rev.Report.TotalDuration),
		len(rev.Report.CompletedTasks),
		len(rev.PendingTasks),
	); err != nil {
		return err
	}

	if rev.ActiveTimer.Active && rev.ActiveTimer.Task != nil {
		_, _ = fmt.Fprintf(w, "Active timer: %s [%s]\n", rev.ActiveTimer.Task.Code, FormatDurationHMS(rev.ActiveTimer.Elapsed))
	}

	if len(rev.Report.CompletedTasks) > 0 {
		_, _ = fmt.Fprintln(w, "\nCOMPLETED TODAY")
		for _, ct := range rev.Report.CompletedTasks {
			_, _ = fmt.Fprintf(w, "  - %s: %s\n", ct.Code, ct.Title)
		}
	}

	if len(rev.PendingTasks) > 0 {
		_, _ = fmt.Fprintln(w, "\nPENDING (CARRY-OVER CANDIDATES)")
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "CODE\tSTATUS\tPRIORITY\tTODAY\tTITLE")
		for _, pt := range rev.PendingTasks {
			_, _ = fmt.Fprintf(
				tw,
				"%s\t%s\t%s\t%s\t%s\n",
				pt.Task.Code,
				pt.Task.Status,
				pt.Task.Priority.String(),
				FormatDurationHMS(pt.TodaySpent),
				pt.Task.Title,
			)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	} else {
		_, _ = fmt.Fprintln(w, "\nNo pending tasks to carry over.")
	}

	return nil
}

type jsonCloseDayPayload struct {
	CarriedOver      []string               `json:"carried_over"`
	MovedToBacklog   []string               `json:"moved_to_backlog"`
	Completed        []string               `json:"completed"`
	Kept             []string               `json:"kept"`
	StoppedTimerTask string                 `json:"stopped_timer_task,omitempty"`
	Summary          jsonDailyReviewPayload `json:"summary"`
}

func writeCloseDayJSON(w io.Writer, outcome service.CloseDayOutcome) error {
	payload := jsonCloseDayPayload{
		CarriedOver:    make([]string, 0, len(outcome.CarriedOver)),
		MovedToBacklog: make([]string, 0, len(outcome.MovedToBacklog)),
		Completed:      make([]string, 0, len(outcome.Completed)),
		Kept:           make([]string, 0, len(outcome.Kept)),
		Summary:        buildDailyReviewJSONPayload(outcome.PostCloseSummary),
	}
	for _, t := range outcome.CarriedOver {
		payload.CarriedOver = append(payload.CarriedOver, t.Code)
	}
	for _, t := range outcome.MovedToBacklog {
		payload.MovedToBacklog = append(payload.MovedToBacklog, t.Code)
	}
	for _, t := range outcome.Completed {
		payload.Completed = append(payload.Completed, t.Code)
	}
	for _, t := range outcome.Kept {
		payload.Kept = append(payload.Kept, t.Code)
	}
	if outcome.StoppedTimerTask != nil {
		payload.StoppedTimerTask = outcome.StoppedTimerTask.Code
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(payload)
}

func writeCloseDayOutput(w io.Writer, outcome service.CloseDayOutcome) error {
	stoppedDesc := "none"
	if outcome.StoppedTimerTask != nil {
		stoppedDesc = outcome.StoppedTimerTask.Code
	}
	if _, err := fmt.Fprintf(
		w,
		"Closed day: carried_over=%d, backlog=%d, done=%d, kept=%d, stopped_timer=%s\n",
		len(outcome.CarriedOver),
		len(outcome.MovedToBacklog),
		len(outcome.Completed),
		len(outcome.Kept),
		stoppedDesc,
	); err != nil {
		return err
	}
	return writeDailyReviewTable(w, outcome.PostCloseSummary)
}
