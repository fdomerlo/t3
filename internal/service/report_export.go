package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

// WorkReportDeps groups the optional services used to assemble a complete work
// report (time tracking, completed tasks, pending tasks, and budgets).
// Report is required; the other fields are nil-safe.
type WorkReportDeps struct {
	Report   *ReportService
	Tasks    *TaskService
	Timers   *TimerService
	Projects *ProjectService
	Cycles   *CycleService
	Budget   *BudgetService
	Now      Clock
}

// WorkReportPendingItem represents an open task included in a work report.
type WorkReportPendingItem struct {
	Task       domain.Task
	ProjectKey string
	Tracked    time.Duration
}

// WorkReport aggregates period time tracking, completed tasks, open/pending
// tasks, and budget/burn-down summaries for export.
type WorkReport struct {
	GeneratedAt  time.Time
	ScopeLabel   string
	ProjectKey   string
	CycleName    string
	Report       Report
	PendingTasks []WorkReportPendingItem
	Budgets      []BudgetSummary
}

// WorkReportSummaryJSON holds top-level numeric and formatted counters.
type WorkReportSummaryJSON struct {
	TotalSeconds    int64  `json:"total_seconds"`
	TotalHMS        string `json:"total_hms"`
	CompletedCount  int    `json:"completed_count"`
	PendingCount    int    `json:"pending_count"`
	InProgressCount int    `json:"in_progress_count"`
	TodoCount       int    `json:"todo_count"`
	BacklogCount    int    `json:"backlog_count"`
	ProjectCount    int    `json:"project_count"`
	BudgetCount     int    `json:"budget_count"`
}

// WorkReportProjectJSON represents time logged per project.
type WorkReportProjectJSON struct {
	ProjectKey   string  `json:"project_key"`
	ProjectName  string  `json:"project_name"`
	TaskCount    int     `json:"task_count"`
	TotalSeconds int64   `json:"total_seconds"`
	DurationHMS  string  `json:"duration_hms"`
	SharePercent float64 `json:"share_percent"`
}

// WorkReportTaskTimeJSON represents time logged per task vs estimate.
type WorkReportTaskTimeJSON struct {
	Code              string  `json:"code"`
	Title             string  `json:"title"`
	ProjectKey        string  `json:"project_key"`
	Status            string  `json:"status"`
	EstimateMinutes   int     `json:"estimate_minutes"`
	TotalSeconds      int64   `json:"total_seconds"`
	DurationHMS       string  `json:"duration_hms"`
	CompliancePercent float64 `json:"compliance_percent"`
	HasEstimate       bool    `json:"has_estimate"`
}

// WorkReportCompletedTaskJSON represents a task completed within the period.
type WorkReportCompletedTaskJSON struct {
	Code            string   `json:"code"`
	Title           string   `json:"title"`
	ProjectKey      string   `json:"project_key"`
	EstimateMinutes int      `json:"estimate_minutes"`
	Labels          []string `json:"labels,omitempty"`
	CompletedAt     string   `json:"completed_at,omitempty"`
}

// WorkReportPendingTaskJSON represents an open task (in_progress, todo, or backlog).
type WorkReportPendingTaskJSON struct {
	Code            string   `json:"code"`
	Title           string   `json:"title"`
	ProjectKey      string   `json:"project_key"`
	Status          string   `json:"status"`
	Priority        string   `json:"priority"`
	EstimateMinutes int      `json:"estimate_minutes"`
	TrackedSeconds  int64    `json:"tracked_seconds"`
	TrackedHMS      string   `json:"tracked_hms"`
	DueDate         string   `json:"due_date,omitempty"`
	Labels          []string `json:"labels,omitempty"`
}

// WorkReportBudgetJSON mirrors budget summary fields for JSON export.
type WorkReportBudgetJSON struct {
	ScopeLabel           string          `json:"scope"`
	ProjectKey           string          `json:"project_key,omitempty"`
	ProjectName          string          `json:"project_name,omitempty"`
	CycleID              *int64          `json:"cycle_id,omitempty"`
	CycleName            string          `json:"cycle_name,omitempty"`
	CycleStatus          string          `json:"cycle_status,omitempty"`
	HasTarget            bool            `json:"has_target"`
	TargetMinutes        int             `json:"target_minutes"`
	EstimatedMinutes     int             `json:"estimated_minutes"`
	TrackedSeconds       int64           `json:"tracked_seconds"`
	TrackedHMS           string          `json:"tracked_hms"`
	RemainingSeconds     int64           `json:"remaining_seconds"`
	PercentUsed          float64         `json:"percent_used"`
	EstimatedPercent     float64         `json:"estimated_percent"`
	OverBudget           bool            `json:"over_budget"`
	OverEstimate         bool            `json:"over_estimate"`
	TaskCount            int             `json:"task_count"`
	EstimatedTaskCount   int             `json:"estimated_task_count"`
	UnestimatedTaskCount int             `json:"unestimated_task_count"`
	CompletedTaskCount   int             `json:"completed_task_count"`
	BurnDownSource       string          `json:"burndown_source,omitempty"`
	BurnDownBaselineMin  int             `json:"burndown_baseline_minutes,omitempty"`
	BurnDown             []BurnDownPoint `json:"burndown,omitempty"`
}

// WorkReportJSON is the structured JSON schema for exported work reports.
type WorkReportJSON struct {
	Version        int                           `json:"version"`
	GeneratedAt    string                        `json:"generated_at"`
	Period         string                        `json:"period"`
	From           string                        `json:"from"`
	To             string                        `json:"to"`
	Timezone       string                        `json:"timezone"`
	Scope          string                        `json:"scope"`
	ProjectKey     string                        `json:"project_key,omitempty"`
	CycleName      string                        `json:"cycle_name,omitempty"`
	Summary        WorkReportSummaryJSON         `json:"summary"`
	Budgets        []WorkReportBudgetJSON        `json:"budgets"`
	ByProject      []WorkReportProjectJSON       `json:"by_project"`
	ByTask         []WorkReportTaskTimeJSON      `json:"by_task"`
	CompletedTasks []WorkReportCompletedTaskJSON `json:"completed_tasks"`
	PendingTasks   []WorkReportPendingTaskJSON   `json:"pending_tasks"`
}

// BuildWorkReport gathers time tracking metrics, completed tasks, pending tasks,
// and budget summaries for the requested period and optional project/cycle scope.
func BuildWorkReport(ctx context.Context, deps WorkReportDeps, input ReportInput) (WorkReport, error) {
	if deps.Report == nil {
		return WorkReport{}, fmt.Errorf("report service not configured")
	}

	rep, err := deps.Report.Generate(ctx, input)
	if err != nil {
		return WorkReport{}, err
	}

	loc := rep.Location
	if loc == nil {
		loc = time.Local
	}
	nowFn := deps.Now
	if nowFn == nil {
		nowFn = deps.Report.now
	}
	if nowFn == nil {
		nowFn = defaultClock
	}

	projKey := domain.NormalizeProjectKey(input.ProjectKey)
	var cycleName string
	if input.CycleID != nil && deps.Cycles != nil {
		if c, cerr := deps.Cycles.GetByID(ctx, *input.CycleID); cerr == nil {
			cycleName = c.Name
		}
	}

	scopeParts := make([]string, 0, 2)
	if projKey != "" {
		scopeParts = append(scopeParts, "Proyecto: "+projKey)
	}
	if cycleName != "" {
		scopeParts = append(scopeParts, "Ciclo: "+cycleName)
	} else if input.CycleID != nil {
		scopeParts = append(scopeParts, fmt.Sprintf("Ciclo #%d", *input.CycleID))
	}
	scopeLabel := "Todos los proyectos"
	if len(scopeParts) > 0 {
		scopeLabel = strings.Join(scopeParts, " · ")
	}

	projKeyByID := make(map[int64]string)
	if deps.Projects != nil {
		if projs, perr := deps.Projects.List(ctx); perr == nil {
			for _, p := range projs {
				projKeyByID[p.ID] = p.Key
			}
		}
	}

	var totals map[int64]time.Duration
	if deps.Timers != nil {
		if tmap, terr := deps.Timers.TotalDurations(ctx); terr == nil {
			totals = tmap
		}
	}

	var pending []WorkReportPendingItem
	if deps.Tasks != nil {
		tasks, err := deps.Tasks.ListTasks(ctx, domain.TaskFilter{
			ProjectKey: projKey,
			CycleID:    input.CycleID,
		})
		if err != nil {
			return WorkReport{}, err
		}
		for _, t := range tasks {
			if t.Status == domain.StatusDone || t.Status == domain.StatusCanceled {
				continue
			}
			pk := taskProjectKey(t, projKeyByID)
			var tracked time.Duration
			if totals != nil {
				tracked = totals[t.ID]
			}
			pending = append(pending, WorkReportPendingItem{
				Task:       t,
				ProjectKey: pk,
				Tracked:    tracked,
			})
		}
		sort.Slice(pending, func(i, j int) bool {
			ri := pendingStatusRank(pending[i].Task.Status)
			rj := pendingStatusRank(pending[j].Task.Status)
			if ri != rj {
				return ri < rj
			}
			if pending[i].Task.Priority != pending[j].Task.Priority {
				return pending[i].Task.Priority > pending[j].Task.Priority
			}
			di := pending[i].Task.DueDate
			dj := pending[j].Task.DueDate
			if (di == nil) != (dj == nil) {
				return di != nil
			}
			if di != nil && dj != nil && !di.Equal(*dj) {
				return di.Before(*dj)
			}
			return pending[i].Task.Code < pending[j].Task.Code
		})
	}

	var budgets []BudgetSummary
	if deps.Budget != nil {
		if projKey != "" || input.CycleID != nil {
			if bs, berr := deps.Budget.Summary(ctx, BudgetScopeInput{
				ProjectKey: projKey,
				CycleID:    input.CycleID,
			}, loc); berr == nil {
				budgets = []BudgetSummary{bs}
			}
		} else {
			if list, berr := deps.Budget.List(ctx, loc); berr == nil {
				budgets = list
			}
		}
	}

	return WorkReport{
		GeneratedAt:  nowFn().UTC(),
		ScopeLabel:   scopeLabel,
		ProjectKey:   projKey,
		CycleName:    cycleName,
		Report:       rep,
		PendingTasks: pending,
		Budgets:      budgets,
	}, nil
}

// EncodeWorkReport serializes a WorkReport as Markdown or JSON.
func EncodeWorkReport(report WorkReport, format TransferFormat) ([]byte, error) {
	if format == "" {
		format = FormatMarkdown
	}
	if _, err := ParseTransferFormat(string(format)); err != nil {
		return nil, err
	}
	switch format {
	case FormatJSON:
		payload := ToWorkReportJSON(report)
		encoded, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("encode work report json: %w", err)
		}
		return append(encoded, '\n'), nil
	default:
		return []byte(FormatWorkReportMarkdown(report)), nil
	}
}

// ToWorkReportJSON converts a WorkReport into its JSON-serializable schema.
func ToWorkReportJSON(wr WorkReport) WorkReportJSON {
	rep := wr.Report
	loc := rep.Location
	if loc == nil {
		loc = time.Local
	}
	fromLabel := rep.From.In(loc).Format(time.DateOnly)
	toLabel := rep.To.AddDate(0, 0, -1).In(loc).Format(time.DateOnly)

	var inProgCnt, todoCnt, backlogCnt int
	pendingJSON := make([]WorkReportPendingTaskJSON, 0, len(wr.PendingTasks))
	for _, item := range wr.PendingTasks {
		switch item.Task.Status {
		case domain.StatusInProgress:
			inProgCnt++
		case domain.StatusTodo:
			todoCnt++
		case domain.StatusBacklog:
			backlogCnt++
		}
		dueStr := ""
		if item.Task.DueDate != nil {
			dueStr = domain.FormatDueDate(item.Task.DueDate)
		}
		pendingJSON = append(pendingJSON, WorkReportPendingTaskJSON{
			Code:            item.Task.Code,
			Title:           item.Task.Title,
			ProjectKey:      item.ProjectKey,
			Status:          string(item.Task.Status),
			Priority:        item.Task.Priority.String(),
			EstimateMinutes: item.Task.EstimateMinutes,
			TrackedSeconds:  int64(item.Tracked / time.Second),
			TrackedHMS:      FormatDurationHMS(item.Tracked),
			DueDate:         dueStr,
			Labels:          domain.NormalizeLabels(item.Task.Labels),
		})
	}

	byProject := make([]WorkReportProjectJSON, 0, len(rep.ByProject))
	for _, p := range rep.ByProject {
		share := 0.0
		if rep.TotalDuration > 0 {
			share = round1((p.Duration.Seconds() / rep.TotalDuration.Seconds()) * 100.0)
		}
		byProject = append(byProject, WorkReportProjectJSON{
			ProjectKey:   p.ProjectKey,
			ProjectName:  p.ProjectName,
			TaskCount:    p.TaskCount,
			TotalSeconds: int64(p.Duration / time.Second),
			DurationHMS:  FormatDurationHMS(p.Duration),
			SharePercent: share,
		})
	}

	byTask := make([]WorkReportTaskTimeJSON, 0, len(rep.ByTask))
	for _, t := range rep.ByTask {
		byTask = append(byTask, WorkReportTaskTimeJSON{
			Code:              t.Task.Code,
			Title:             t.Task.Title,
			ProjectKey:        t.ProjectKey,
			Status:            string(t.Task.Status),
			EstimateMinutes:   t.EstimateMinutes,
			TotalSeconds:      int64(t.Duration / time.Second),
			DurationHMS:       FormatDurationHMS(t.Duration),
			CompliancePercent: t.CompliancePercent,
			HasEstimate:       t.HasEstimate,
		})
	}

	completedJSON := make([]WorkReportCompletedTaskJSON, 0, len(rep.CompletedTasks))
	for _, ct := range rep.CompletedTasks {
		compStr := ""
		if ct.CompletedAt != nil {
			compStr = ct.CompletedAt.In(loc).Format(time.RFC3339)
		}
		completedJSON = append(completedJSON, WorkReportCompletedTaskJSON{
			Code:            ct.Code,
			Title:           ct.Title,
			ProjectKey:      codeProjectKey(ct.Code),
			EstimateMinutes: ct.EstimateMinutes,
			Labels:          domain.NormalizeLabels(ct.Labels),
			CompletedAt:     compStr,
		})
	}

	budgetsJSON := make([]WorkReportBudgetJSON, 0, len(wr.Budgets))
	for _, b := range wr.Budgets {
		jb := WorkReportBudgetJSON{
			ScopeLabel:           b.ScopeLabel,
			ProjectKey:           b.ProjectKey,
			ProjectName:          b.ProjectName,
			CycleName:            "",
			HasTarget:            b.HasTarget,
			TargetMinutes:        b.TargetMinutes,
			EstimatedMinutes:     b.EstimatedMinutes,
			TrackedSeconds:       int64(b.Tracked / time.Second),
			TrackedHMS:           FormatDurationHMS(b.Tracked),
			RemainingSeconds:     int64(b.Remaining / time.Second),
			PercentUsed:          b.PercentUsed,
			EstimatedPercent:     b.EstimatedPercent,
			OverBudget:           b.OverBudget,
			OverEstimate:         b.OverEstimate,
			TaskCount:            b.TaskCount,
			EstimatedTaskCount:   b.EstimatedTaskCount,
			UnestimatedTaskCount: b.UnestimatedTaskCount,
			CompletedTaskCount:   b.CompletedTaskCount,
			BurnDownSource:       b.BurnDownSource,
			BurnDownBaselineMin:  b.BurnDownBaselineMin,
			BurnDown:             b.BurnDown,
		}
		if b.Cycle != nil {
			id := b.Cycle.ID
			jb.CycleID = &id
			jb.CycleName = b.Cycle.Name
			jb.CycleStatus = string(b.Cycle.Status)
		}
		budgetsJSON = append(budgetsJSON, jb)
	}

	return WorkReportJSON{
		Version:     1,
		GeneratedAt: wr.GeneratedAt.In(loc).Format(time.RFC3339),
		Period:      rep.Period,
		From:        fromLabel,
		To:          toLabel,
		Timezone:    loc.String(),
		Scope:       wr.ScopeLabel,
		ProjectKey:  wr.ProjectKey,
		CycleName:   wr.CycleName,
		Summary: WorkReportSummaryJSON{
			TotalSeconds:    int64(rep.TotalDuration / time.Second),
			TotalHMS:        FormatDurationHMS(rep.TotalDuration),
			CompletedCount:  len(rep.CompletedTasks),
			PendingCount:    len(wr.PendingTasks),
			InProgressCount: inProgCnt,
			TodoCount:       todoCnt,
			BacklogCount:    backlogCnt,
			ProjectCount:    len(rep.ByProject),
			BudgetCount:     len(wr.Budgets),
		},
		Budgets:        budgetsJSON,
		ByProject:      byProject,
		ByTask:         byTask,
		CompletedTasks: completedJSON,
		PendingTasks:   pendingJSON,
	}
}

// FormatWorkReportMarkdown renders a readable, shareable Markdown work report.
func FormatWorkReportMarkdown(wr WorkReport) string {
	rep := wr.Report
	loc := rep.Location
	if loc == nil {
		loc = time.Local
	}
	fromLabel := rep.From.In(loc).Format(time.DateOnly)
	toLabel := rep.To.AddDate(0, 0, -1).In(loc).Format(time.DateOnly)
	genLabel := wr.GeneratedAt.In(loc).Format("2006-01-02 15:04")

	var inProgCnt, todoCnt, backlogCnt int
	for _, item := range wr.PendingTasks {
		switch item.Task.Status {
		case domain.StatusInProgress:
			inProgCnt++
		case domain.StatusTodo:
			todoCnt++
		case domain.StatusBacklog:
			backlogCnt++
		}
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("# Informe de trabajo (%s)\n\n", rep.Period))
	b.WriteString(fmt.Sprintf("> **Período:** %s .. %s (%s)  \n", fromLabel, toLabel, loc.String()))
	b.WriteString(fmt.Sprintf("> **Ámbito:** %s  \n", wr.ScopeLabel))
	b.WriteString(fmt.Sprintf("> **Generado:** %s\n\n", genLabel))

	// Executive summary
	b.WriteString("## Resumen\n\n")
	b.WriteString(fmt.Sprintf("- **Tiempo total registrado:** %s\n", FormatDurationHMS(rep.TotalDuration)))
	b.WriteString(fmt.Sprintf("- **Tareas completadas en el período:** %d\n", len(rep.CompletedTasks)))
	b.WriteString(fmt.Sprintf(
		"- **Tareas por hacer / pendientes:** %d (en curso: %d, por hacer: %d, backlog: %d)\n",
		len(wr.PendingTasks),
		inProgCnt,
		todoCnt,
		backlogCnt,
	))
	b.WriteString(fmt.Sprintf("- **Proyectos con actividad:** %d\n", len(rep.ByProject)))
	b.WriteString(fmt.Sprintf("- **Presupuestos:** %d\n\n", len(wr.Budgets)))

	// Budgets
	b.WriteString("## Presupuestos y burn-down\n\n")
	if len(wr.Budgets) == 0 {
		b.WriteString("_Sin presupuestos configurados._\n\n")
	} else {
		b.WriteString("| Ámbito | Objetivo | Estimado | Registrado | Restante / Excedido | Uso | Estado |\n")
		b.WriteString("| --- | ---: | ---: | ---: | ---: | ---: | --- |\n")
		for _, bs := range wr.Budgets {
			targetStr := "-"
			remStr := "-"
			pctStr := "-"
			stateStr := "Sin objetivo"
			if bs.HasTarget {
				targetStr = formatReportMinutes(bs.TargetMinutes)
				if bs.OverBudget {
					remStr = "-" + FormatDurationHMS(-bs.Remaining)
					stateStr = "EXCEDIDO"
				} else {
					remStr = FormatDurationHMS(bs.Remaining)
					if bs.TaskCount > 0 && bs.CompletedTaskCount == bs.TaskCount {
						stateStr = "Completado"
					} else {
						stateStr = "OK"
					}
				}
				pctStr = fmt.Sprintf("%.1f%%", bs.PercentUsed)
			}
			b.WriteString(fmt.Sprintf(
				"| %s | %s | %s | %s | %s | %s | %s |\n",
				escapeMDCell(bs.ScopeLabel),
				targetStr,
				formatReportMinutes(bs.EstimatedMinutes),
				FormatDurationHMS(bs.Tracked),
				remStr,
				pctStr,
				stateStr,
			))
		}
		b.WriteString("\n")

		for _, bs := range wr.Budgets {
			if len(bs.BurnDown) == 0 || bs.BurnDownBaselineMin <= 0 {
				continue
			}
			src := "estimado"
			if bs.BurnDownSource == "target" {
				src = "objetivo"
			}
			b.WriteString(fmt.Sprintf("### Burn-down: %s (base %s: %s)\n\n", bs.ScopeLabel, src, formatReportMinutes(bs.BurnDownBaselineMin)))
			b.WriteString("| Día | Fecha | Ideal (m) | Acumulado (m) | Restante (m) |\n")
			b.WriteString("| ---: | --- | ---: | ---: | ---: |\n")
			for _, pt := range bs.BurnDown {
				rem := "-"
				if !pt.IsFuture && pt.RemainingMinutes != nil {
					rem = fmt.Sprintf("%.1f", *pt.RemainingMinutes)
				}
				b.WriteString(fmt.Sprintf(
					"| D%d | %s | %.1f | %.1f | %s |\n",
					pt.DayIndex,
					pt.Date,
					pt.IdealMinutes,
					pt.ActualTrackedMin,
					rem,
				))
			}
			b.WriteString("\n")
		}
	}

	// Time breakdown
	b.WriteString("## Tiempos registrados\n\n")
	b.WriteString("### Por proyecto\n\n")
	if len(rep.ByProject) == 0 {
		b.WriteString("_Sin registros de tiempo en este período._\n\n")
	} else {
		b.WriteString("| Proyecto | Nombre | Tareas | Tiempo | % |\n")
		b.WriteString("| --- | --- | ---: | ---: | ---: |\n")
		for _, p := range rep.ByProject {
			share := 0.0
			if rep.TotalDuration > 0 {
				share = (p.Duration.Seconds() / rep.TotalDuration.Seconds()) * 100.0
			}
			b.WriteString(fmt.Sprintf(
				"| %s | %s | %d | %s | %.1f%% |\n",
				escapeMDCell(p.ProjectKey),
				escapeMDCell(p.ProjectName),
				p.TaskCount,
				FormatDurationHMS(p.Duration),
				share,
			))
		}
		b.WriteString("\n")
	}

	b.WriteString("### Por tarea (Estimado vs Real)\n\n")
	if len(rep.ByTask) == 0 {
		b.WriteString("_Sin sesiones registradas en este período._\n\n")
	} else {
		b.WriteString("| Código | Proyecto | Estado | Estimado | Real | Cumplimiento | Título |\n")
		b.WriteString("| --- | --- | --- | ---: | ---: | ---: | --- |\n")
		for _, bt := range rep.ByTask {
			comp := "-"
			if bt.HasEstimate {
				comp = fmt.Sprintf("%.1f%%", bt.CompliancePercent)
			}
			b.WriteString(fmt.Sprintf(
				"| %s | %s | %s | %s | %s | %s | %s |\n",
				bt.Task.Code,
				bt.ProjectKey,
				bt.Task.Status,
				formatReportMinutes(bt.EstimateMinutes),
				FormatDurationHMS(bt.Duration),
				comp,
				escapeMDCell(bt.Task.Title),
			))
		}
		b.WriteString("\n")
	}

	// Completed tasks
	b.WriteString(fmt.Sprintf("## Tareas completadas (%d)\n\n", len(rep.CompletedTasks)))
	if len(rep.CompletedTasks) == 0 {
		b.WriteString("_Ninguna tarea completada en este período._\n\n")
	} else {
		for _, t := range rep.CompletedTasks {
			meta := ""
			if t.CompletedAt != nil {
				meta = fmt.Sprintf(" _(completada %s)_", t.CompletedAt.In(loc).Format("2006-01-02 15:04"))
			}
			b.WriteString(fmt.Sprintf("- [x] **%s** %s%s\n", t.Code, t.Title, meta))
		}
		b.WriteString("\n")
	}

	// Pending tasks
	b.WriteString(fmt.Sprintf("## Tareas por hacer / pendientes (%d)\n\n", len(wr.PendingTasks)))
	if len(wr.PendingTasks) == 0 {
		b.WriteString("_Sin tareas pendientes._\n")
	} else {
		for _, item := range wr.PendingTasks {
			t := item.Task
			tags := []string{fmt.Sprintf("estado:%s", t.Status)}
			if t.Priority != domain.PriorityNone {
				tags = append(tags, fmt.Sprintf("prio:%s", t.Priority.String()))
			}
			if t.EstimateMinutes > 0 {
				tags = append(tags, fmt.Sprintf("est:%s", formatReportMinutes(t.EstimateMinutes)))
			}
			if item.Tracked > 0 {
				tags = append(tags, fmt.Sprintf("real:%s", FormatDurationHMS(item.Tracked)))
			}
			if t.DueDate != nil {
				tags = append(tags, fmt.Sprintf("due:%s", domain.FormatDueDate(t.DueDate)))
			}
			if len(t.Labels) > 0 {
				tags = append(tags, fmt.Sprintf("labels:%s", strings.Join(domain.NormalizeLabels(t.Labels), ",")))
			}
			b.WriteString(fmt.Sprintf("- [ ] **%s** %s `%s`\n", t.Code, t.Title, strings.Join(tags, " · ")))
		}
	}

	return b.String()
}

func pendingStatusRank(status domain.TaskStatus) int {
	switch status {
	case domain.StatusInProgress:
		return 0
	case domain.StatusTodo:
		return 1
	case domain.StatusBacklog:
		return 2
	default:
		return 3
	}
}

func taskProjectKey(t domain.Task, projKeyByID map[int64]string) string {
	if pk, ok := projKeyByID[t.ProjectID]; ok && pk != "" {
		return pk
	}
	return codeProjectKey(t.Code)
}

func codeProjectKey(code string) string {
	if idx := strings.IndexByte(code, '-'); idx > 0 {
		return strings.ToUpper(code[:idx])
	}
	return ""
}

func formatReportMinutes(mins int) string {
	if mins <= 0 {
		return "-"
	}
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	h := mins / 60
	m := mins % 60
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%dm", h, m)
}

func escapeMDCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.ReplaceAll(s, "|", `\|`)
}
