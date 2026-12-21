package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/doctor"
	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

type reportProjectPayload struct {
	ProjectKey      string `json:"project_key"`
	ProjectName     string `json:"project_name"`
	DurationSeconds int64  `json:"duration_seconds"`
	DurationHuman   string `json:"duration_human"`
	TaskCount       int    `json:"task_count"`
}

type reportTaskPayload struct {
	Code              string  `json:"code"`
	ProjectKey        string  `json:"project_key"`
	Title             string  `json:"title"`
	Status            string  `json:"status"`
	DurationSeconds   int64   `json:"duration_seconds"`
	DurationHuman     string  `json:"duration_human"`
	EstimateMinutes   int     `json:"estimate_minutes"`
	HasEstimate       bool    `json:"has_estimate"`
	CompliancePercent float64 `json:"compliance_percent,omitempty"`
}

type reportPayload struct {
	Period         string                 `json:"period"`
	From           string                 `json:"from"`
	To             string                 `json:"to"`
	TotalSeconds   int64                  `json:"total_seconds"`
	TotalHuman     string                 `json:"total_human"`
	ByProject      []reportProjectPayload `json:"by_project"`
	ByTask         []reportTaskPayload    `json:"by_task"`
	CompletedTasks []taskItem             `json:"completed_tasks"`
	Budget         *budgetPayload         `json:"budget,omitempty"`
}

type budgetBurnDownPoint struct {
	Date             string   `json:"date"`
	DayIndex         int      `json:"day_index"`
	IdealMinutes     float64  `json:"ideal_minutes"`
	ActualTrackedMin float64  `json:"actual_tracked_minutes"`
	RemainingMinutes *float64 `json:"remaining_minutes,omitempty"`
	IsFuture         bool     `json:"is_future"`
}

type budgetPayload struct {
	Scope                string                `json:"scope"`
	ProjectKey           string                `json:"project_key,omitempty"`
	ProjectName          string                `json:"project_name,omitempty"`
	CycleID              *int64                `json:"cycle_id,omitempty"`
	CycleName            string                `json:"cycle_name,omitempty"`
	CycleStatus          string                `json:"cycle_status,omitempty"`
	HasTarget            bool                  `json:"has_target"`
	TargetMinutes        int                   `json:"target_minutes"`
	EstimatedMinutes     int                   `json:"estimated_minutes"`
	TrackedSeconds       int64                 `json:"tracked_seconds"`
	TrackedHuman         string                `json:"tracked_human"`
	RemainingSeconds     int64                 `json:"remaining_seconds"`
	PercentUsed          float64               `json:"percent_used"`
	EstimatedPercent     float64               `json:"estimated_percent"`
	OverBudget           bool                  `json:"over_budget"`
	OverEstimate         bool                  `json:"over_estimate"`
	TaskCount            int                   `json:"task_count"`
	EstimatedTaskCount   int                   `json:"estimated_task_count"`
	UnestimatedTaskCount int                   `json:"unestimated_task_count"`
	CompletedTaskCount   int                   `json:"completed_task_count"`
	BurnDownSource       string                `json:"burndown_source,omitempty"`
	BurnDownBaselineMin  int                   `json:"burndown_baseline_minutes,omitempty"`
	BurnDown             []budgetBurnDownPoint `json:"burndown,omitempty"`
}

func toBudgetPayload(sum service.BudgetSummary) budgetPayload {
	out := budgetPayload{
		Scope:                sum.ScopeLabel,
		ProjectKey:           sum.ProjectKey,
		ProjectName:          sum.ProjectName,
		HasTarget:            sum.HasTarget,
		TargetMinutes:        sum.TargetMinutes,
		EstimatedMinutes:     sum.EstimatedMinutes,
		TrackedSeconds:       int64(sum.Tracked / time.Second),
		TrackedHuman:         service.FormatDurationHMS(sum.Tracked),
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
		out.BurnDown = make([]budgetBurnDownPoint, 0, len(sum.BurnDown))
		for _, pt := range sum.BurnDown {
			out.BurnDown = append(out.BurnDown, budgetBurnDownPoint{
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

func (s *Server) handleBudget(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Action        string `json:"action"`
		Project       string `json:"project"`
		Cycle         string `json:"cycle"`
		TargetMinutes *int   `json:"target_minutes"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		if strings.TrimSpace(args.Project) != "" || strings.TrimSpace(args.Cycle) != "" {
			action = "show"
		} else {
			action = "list"
		}
	}

	switch action {
	case "list":
		items, err := s.budgets.List(ctx, s.location)
		if err != nil {
			return nil, err
		}
		out := make([]budgetPayload, 0, len(items))
		for _, item := range items {
			out = append(out, toBudgetPayload(item))
		}
		return map[string]any{"budgets": out}, nil

	case "show":
		cycleID, err := s.resolveOptionalCycleID(ctx, args.Cycle)
		if err != nil {
			return nil, err
		}
		sum, err := s.budgets.Summary(ctx, service.BudgetScopeInput{
			ProjectKey: args.Project,
			CycleID:    cycleID,
		}, s.location)
		if err != nil {
			return nil, err
		}
		return toBudgetPayload(sum), nil

	case "set":
		if args.TargetMinutes == nil {
			return nil, fmt.Errorf("%w: target_minutes is required for action 'set'", domain.ErrInvalidInput)
		}
		cycleID, err := s.resolveOptionalCycleID(ctx, args.Cycle)
		if err != nil {
			return nil, err
		}
		sum, err := s.budgets.Set(ctx, service.SetBudgetInput{
			ProjectKey:    args.Project,
			CycleID:       cycleID,
			TargetMinutes: *args.TargetMinutes,
		})
		if err != nil {
			return nil, err
		}
		return toBudgetPayload(sum), nil

	case "delete":
		cycleID, err := s.resolveOptionalCycleID(ctx, args.Cycle)
		if err != nil {
			return nil, err
		}
		if err := s.budgets.Delete(ctx, service.BudgetScopeInput{
			ProjectKey: args.Project,
			CycleID:    cycleID,
		}); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true}, nil

	default:
		return nil, fmt.Errorf("%w: invalid budget action %q (must be list, show, set, or delete)", domain.ErrInvalidInput, args.Action)
	}
}

func (s *Server) buildReportPayload(ctx context.Context, rep service.Report) (reportPayload, error) {
	byProject := make([]reportProjectPayload, 0, len(rep.ByProject))
	for _, p := range rep.ByProject {
		byProject = append(byProject, reportProjectPayload{
			ProjectKey:      p.ProjectKey,
			ProjectName:     p.ProjectName,
			DurationSeconds: int64(p.Duration / time.Second),
			DurationHuman:   service.FormatDurationHMS(p.Duration),
			TaskCount:       p.TaskCount,
		})
	}

	byTask := make([]reportTaskPayload, 0, len(rep.ByTask))
	for _, item := range rep.ByTask {
		byTask = append(byTask, reportTaskPayload{
			Code:              item.Task.Code,
			ProjectKey:        item.ProjectKey,
			Title:             item.Task.Title,
			Status:            string(item.Task.Status),
			DurationSeconds:   int64(item.Duration / time.Second),
			DurationHuman:     service.FormatDurationHMS(item.Duration),
			EstimateMinutes:   item.EstimateMinutes,
			HasEstimate:       item.HasEstimate,
			CompliancePercent: item.CompliancePercent,
		})
	}

	completed, err := s.tasksToItems(ctx, rep.CompletedTasks)
	if err != nil {
		return reportPayload{}, err
	}

	return reportPayload{
		Period:         rep.Period,
		From:           rep.From.Format("2006-01-02"),
		To:             rep.To.AddDate(0, 0, -1).Format("2006-01-02"),
		TotalSeconds:   int64(rep.TotalDuration / time.Second),
		TotalHuman:     service.FormatDurationHMS(rep.TotalDuration),
		ByProject:      byProject,
		ByTask:         byTask,
		CompletedTasks: completed,
	}, nil
}

func (s *Server) resolveOptionalCycleID(ctx context.Context, cycleRaw string) (*int64, error) {
	trimmed := strings.TrimSpace(cycleRaw)
	if trimmed == "" {
		return nil, nil
	}
	cycleID, noCycle, err := s.cycles.ResolveFilter(ctx, trimmed)
	if err != nil {
		return nil, err
	}
	if noCycle {
		return nil, fmt.Errorf("%w: cycle filter cannot be 'none' for report/review (use 'active' or cycle ID)", domain.ErrInvalidInput)
	}
	return cycleID, nil
}

func (s *Server) handleReport(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Period  string `json:"period"`
		From    string `json:"from"`
		To      string `json:"to"`
		Project string `json:"project"`
		Cycle   string `json:"cycle"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	cycleID, err := s.resolveOptionalCycleID(ctx, args.Cycle)
	if err != nil {
		return nil, err
	}

	rep, err := s.reports.Generate(ctx, service.ReportInput{
		Period:     args.Period,
		From:       args.From,
		To:         args.To,
		ProjectKey: args.Project,
		CycleID:    cycleID,
		Location:   s.location,
	})
	if err != nil {
		return nil, err
	}
	payload, err := s.buildReportPayload(ctx, rep)
	if err != nil {
		return nil, err
	}
	if s.budgets != nil && (strings.TrimSpace(args.Project) != "" || cycleID != nil) {
		if bs, err := s.budgets.Summary(ctx, service.BudgetScopeInput{
			ProjectKey: args.Project,
			CycleID:    cycleID,
		}, s.location); err == nil {
			bp := toBudgetPayload(bs)
			payload.Budget = &bp
		}
	}
	return payload, nil
}

func (s *Server) buildDailyReviewPayload(ctx context.Context, rev service.DailyReview) (map[string]any, error) {
	repPayload, err := s.buildReportPayload(ctx, rev.Report)
	if err != nil {
		return nil, err
	}

	pendingOut := make([]map[string]any, 0, len(rev.PendingTasks))
	for _, item := range rev.PendingTasks {
		taskPayload, err := s.taskToItem(ctx, item.Task)
		if err != nil {
			return nil, err
		}
		pendingOut = append(pendingOut, map[string]any{
			"task":                taskPayload,
			"has_time_logs":       item.HasTimeLogs,
			"today_spent_seconds": int64(item.TodaySpent / time.Second),
		})
	}

	activePayload := map[string]any{"active": rev.ActiveTimer.Active}
	if rev.ActiveTimer.Active {
		activePayload["task_code"] = rev.ActiveTimer.Task.Code
		activePayload["task_title"] = rev.ActiveTimer.Task.Title
		activePayload["elapsed_seconds"] = int64(rev.ActiveTimer.Elapsed / time.Second)
	}

	return map[string]any{
		"report":        repPayload,
		"pending_tasks": pendingOut,
		"active_timer":  activePayload,
	}, nil
}

func (s *Server) handleReview(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Action    string `json:"action"`
		Project   string `json:"project"`
		Cycle     string `json:"cycle"`
		Decisions []struct {
			Code   string `json:"code"`
			Action string `json:"action"`
		} `json:"decisions"`
		CarryAllPending bool `json:"carry_all_pending"`
		StopActiveTimer bool `json:"stop_active_timer"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "status"
	}

	cycleID, err := s.resolveOptionalCycleID(ctx, args.Cycle)
	if err != nil {
		return nil, err
	}

	switch action {
	case "status":
		rev, err := s.reviews.GetDailyReview(ctx, service.DailyReviewInput{
			ProjectKey: args.Project,
			CycleID:    cycleID,
			Location:   s.location,
		})
		if err != nil {
			return nil, err
		}
		return s.buildDailyReviewPayload(ctx, rev)

	case "close":
		decisions := make([]service.TaskCloseDecision, 0, len(args.Decisions))
		for _, dec := range args.Decisions {
			parsed, err := service.ParseCarryOverAction(dec.Action)
			if err != nil {
				return nil, err
			}
			decisions = append(decisions, service.TaskCloseDecision{
				Ref:    dec.Code,
				Action: parsed,
			})
		}
		outcome, err := s.reviews.CloseDay(ctx, service.CloseDayInput{
			Decisions:       decisions,
			CarryAllPending: args.CarryAllPending,
			StopActiveTimer: args.StopActiveTimer,
			ProjectKey:      args.Project,
			CycleID:         cycleID,
			Location:        s.location,
		})
		if err != nil {
			return nil, err
		}

		carried, err := s.tasksToItems(ctx, outcome.CarriedOver)
		if err != nil {
			return nil, err
		}
		backlog, err := s.tasksToItems(ctx, outcome.MovedToBacklog)
		if err != nil {
			return nil, err
		}
		completed, err := s.tasksToItems(ctx, outcome.Completed)
		if err != nil {
			return nil, err
		}
		kept, err := s.tasksToItems(ctx, outcome.Kept)
		if err != nil {
			return nil, err
		}
		postSummary, err := s.buildDailyReviewPayload(ctx, outcome.PostCloseSummary)
		if err != nil {
			return nil, err
		}

		var stoppedTask *taskItem
		if outcome.StoppedTimerTask != nil {
			item, err := s.taskToItem(ctx, *outcome.StoppedTimerTask)
			if err != nil {
				return nil, err
			}
			stoppedTask = &item
		}

		return map[string]any{
			"carried_over":       carried,
			"moved_to_backlog":   backlog,
			"completed":          completed,
			"kept":               kept,
			"stopped_timer_task": stoppedTask,
			"post_close_summary": postSummary,
		}, nil

	default:
		return nil, fmt.Errorf("%w: invalid review action %q (must be status or close)", domain.ErrInvalidInput, args.Action)
	}
}

func (s *Server) handleSync(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Action string `json:"action"`
		Fetch  bool   `json:"fetch"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "status"
	}

	switch action {
	case "status":
		st, err := s.syncSvc.Status(ctx, service.SyncOptions{}.Overrides, args.Fetch)
		if err != nil {
			return nil, err
		}
		st.Remote = doctor.RedactURLCredentials(st.Remote)
		return st, nil
	case "pull":
		res, err := s.syncSvc.Pull(ctx, service.SyncOptions{})
		if err != nil {
			return nil, err
		}
		res.Remote = doctor.RedactURLCredentials(res.Remote)
		res.Message = doctor.RedactSecrets(res.Message)
		return res, nil
	case "push":
		res, err := s.syncSvc.Push(ctx, service.SyncOptions{})
		if err != nil {
			return nil, err
		}
		res.Remote = doctor.RedactURLCredentials(res.Remote)
		res.Message = doctor.RedactSecrets(res.Message)
		return res, nil
	case "sync":
		res, err := s.syncSvc.Sync(ctx, service.SyncOptions{})
		if err != nil {
			return nil, err
		}
		res.Remote = doctor.RedactURLCredentials(res.Remote)
		res.Message = doctor.RedactSecrets(res.Message)
		return res, nil
	default:
		return nil, fmt.Errorf("%w: invalid sync action %q (must be status, pull, push, or sync)", domain.ErrInvalidInput, args.Action)
	}
}
