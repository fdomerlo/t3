package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/t3/internal/service"
)

func newReportCmd(rt *appRuntime) *cobra.Command {
	var (
		period     string
		fromDate   string
		toDate     string
		projectKey string
		cycleRaw   string
		asJSON     bool
		formatRaw  string
		outputPath string
	)

	cmd := &cobra.Command{
		Use:   "report",
		Short: "Show or export time tracking and work report (completed, pending, time, budgets)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycleID, err := resolveCycleIDOnly(cmd.Context(), svcs, cycleRaw)
			if err != nil {
				return err
			}

			input := service.ReportInput{
				Period:     period,
				From:       fromDate,
				To:         toDate,
				ProjectKey: projectKey,
				CycleID:    cycleID,
				Location:   rt.location,
			}

			if strings.TrimSpace(outputPath) != "" || strings.TrimSpace(formatRaw) != "" {
				format, err := resolveWorkReportFormat(formatRaw, outputPath, asJSON)
				if err != nil {
					return err
				}
				wr, err := service.BuildWorkReport(cmd.Context(), service.WorkReportDeps{
					Report:   svcs.report,
					Tasks:    svcs.task,
					Timers:   svcs.timer,
					Projects: svcs.project,
					Cycles:   svcs.cycle,
					Budget:   svcs.budget,
					Now:      rt.clock,
				}, input)
				if err != nil {
					return err
				}
				payload, err := service.EncodeWorkReport(wr, format)
				if err != nil {
					return err
				}
				outPath := strings.TrimSpace(outputPath)
				if outPath == "" || outPath == "-" {
					_, err = cmd.OutOrStdout().Write(payload)
					return err
				}
				if parent := filepath.Dir(outPath); parent != "" && parent != "." {
					if err := os.MkdirAll(parent, 0o755); err != nil {
						return fmt.Errorf("create report output dir %q: %w", parent, err)
					}
				}
				if err := os.WriteFile(outPath, payload, 0o644); err != nil {
					return fmt.Errorf("write report file %q: %w", outPath, err)
				}
				_, err = fmt.Fprintf(
					cmd.OutOrStdout(),
					"Exported work report (%s, completed=%d, pending=%d, budgets=%d) to %s (%d bytes)\n",
					format,
					len(wr.Report.CompletedTasks),
					len(wr.PendingTasks),
					len(wr.Budgets),
					outPath,
					len(payload),
				)
				return err
			}

			report, err := svcs.report.Generate(cmd.Context(), input)
			if err != nil {
				return err
			}

			var budgetSum *service.BudgetSummary
			if strings.TrimSpace(projectKey) != "" || cycleID != nil {
				if bs, err := svcs.budget.Summary(cmd.Context(), service.BudgetScopeInput{
					ProjectKey: projectKey,
					CycleID:    cycleID,
				}, rt.location); err == nil {
					budgetSum = &bs
				}
			}

			if asJSON {
				return writeReportJSON(cmd.OutOrStdout(), report, budgetSum)
			}
			return writeReportTable(cmd.OutOrStdout(), report, budgetSum)
		},
	}

	cmd.Flags().StringVar(&period, "period", "", "Report period (today|yesterday|week)")
	cmd.Flags().StringVar(&fromDate, "from", "", "Start local date (YYYY-MM-DD)")
	cmd.Flags().StringVar(&toDate, "to", "", "End local date inclusive (YYYY-MM-DD)")
	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Filter by project key")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Filter by cycle (active|<id>)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output report as JSON")
	cmd.Flags().StringVarP(&formatRaw, "format", "f", "", "Work report export format (md|json; auto-detected from --output, defaults to md)")
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Export full work report to file (or '-' for stdout)")

	return cmd
}

func resolveWorkReportFormat(formatRaw, outputPath string, asJSON bool) (service.TransferFormat, error) {
	if strings.TrimSpace(formatRaw) != "" {
		return service.ParseTransferFormat(formatRaw)
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(outputPath)))
	switch ext {
	case ".json":
		return service.FormatJSON, nil
	case ".md", ".markdown":
		return service.FormatMarkdown, nil
	}
	if asJSON {
		return service.FormatJSON, nil
	}
	return service.FormatMarkdown, nil
}

type jsonProjectReportItem struct {
	ProjectKey   string `json:"project_key"`
	ProjectName  string `json:"project_name"`
	TaskCount    int    `json:"task_count"`
	TotalSeconds int64  `json:"total_seconds"`
	DurationHMS  string `json:"duration_hms"`
}

type jsonTaskReportItem struct {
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

type jsonCompletedTaskItem struct {
	Code        string `json:"code"`
	Title       string `json:"title"`
	CompletedAt string `json:"completed_at"`
}

type jsonReportPayload struct {
	Period         string                  `json:"period"`
	From           string                  `json:"from"`
	To             string                  `json:"to"`
	Timezone       string                  `json:"timezone"`
	TotalSeconds   int64                   `json:"total_seconds"`
	TotalHMS       string                  `json:"total_hms"`
	CompletedCount int                     `json:"completed_count"`
	ByProject      []jsonProjectReportItem `json:"by_project"`
	ByTask         []jsonTaskReportItem    `json:"by_task"`
	CompletedTasks []jsonCompletedTaskItem `json:"completed_tasks"`
	Budget         *jsonBudgetSummary      `json:"budget,omitempty"`
}

func writeReportJSON(w interface{ Write([]byte) (int, error) }, report service.Report, budget *service.BudgetSummary) error {
	loc := report.Location
	if loc == nil {
		loc = time.Local
	}
	fromLabel := report.From.In(loc).Format(time.DateOnly)
	toLabel := report.To.AddDate(0, 0, -1).In(loc).Format(time.DateOnly)

	payload := jsonReportPayload{
		Period:         report.Period,
		From:           fromLabel,
		To:             toLabel,
		Timezone:       loc.String(),
		TotalSeconds:   int64(report.TotalDuration / time.Second),
		TotalHMS:       FormatDurationHMS(report.TotalDuration),
		CompletedCount: len(report.CompletedTasks),
		ByProject:      make([]jsonProjectReportItem, 0, len(report.ByProject)),
		ByTask:         make([]jsonTaskReportItem, 0, len(report.ByTask)),
		CompletedTasks: make([]jsonCompletedTaskItem, 0, len(report.CompletedTasks)),
	}

	for _, p := range report.ByProject {
		payload.ByProject = append(payload.ByProject, jsonProjectReportItem{
			ProjectKey:   p.ProjectKey,
			ProjectName:  p.ProjectName,
			TaskCount:    p.TaskCount,
			TotalSeconds: int64(p.Duration / time.Second),
			DurationHMS:  FormatDurationHMS(p.Duration),
		})
	}
	for _, t := range report.ByTask {
		payload.ByTask = append(payload.ByTask, jsonTaskReportItem{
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
	for _, ct := range report.CompletedTasks {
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

	if budget != nil {
		bs := toJSONBudgetSummary(*budget)
		payload.Budget = &bs
	}

	return writeJSON(w, payload)
}

func writeReportTable(w interface{ Write([]byte) (int, error) }, report service.Report, budget *service.BudgetSummary) error {
	loc := report.Location
	if loc == nil {
		loc = time.Local
	}
	fromLabel := report.From.In(loc).Format(time.DateOnly)
	toLabel := report.To.AddDate(0, 0, -1).In(loc).Format(time.DateOnly)

	if _, err := fmt.Fprintf(
		w,
		"Report (%s): %s .. %s (%s)  |  Total: %s  |  Completed: %d\n",
		report.Period,
		fromLabel,
		toLabel,
		loc.String(),
		FormatDurationHMS(report.TotalDuration),
		len(report.CompletedTasks),
	); err != nil {
		return err
	}

	if budget != nil && (budget.HasTarget || budget.EstimatedMinutes > 0) {
		targetLabel := "-"
		if budget.HasTarget {
			targetLabel = fmt.Sprintf("%s (%.1f%%)", FormatEstimate(budget.TargetMinutes), budget.PercentUsed)
			if budget.OverBudget {
				targetLabel += " [over]"
			}
		}
		_, _ = fmt.Fprintf(
			w,
			"Budget (%s): target %s  |  est %s  |  tracked %s\n",
			budget.ScopeLabel,
			targetLabel,
			FormatEstimate(budget.EstimatedMinutes),
			FormatDurationHMS(budget.Tracked),
		)
	}

	if len(report.ByProject) == 0 && len(report.ByTask) == 0 {
		_, err := fmt.Fprintln(w, "\nNo time entries logged in this period.")
		return err
	}

	if len(report.ByProject) > 0 {
		_, _ = fmt.Fprintln(w, "\nBY PROJECT")
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "PROJECT\tNAME\tTASKS\tDURATION")
		for _, p := range report.ByProject {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", p.ProjectKey, p.ProjectName, p.TaskCount, FormatDurationHMS(p.Duration))
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}

	if len(report.ByTask) > 0 {
		_, _ = fmt.Fprintln(w, "\nBY TASK")
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "CODE\tPROJECT\tEST\tACTUAL\tCOMPLIANCE\tTITLE")
		for _, t := range report.ByTask {
			comp := "-"
			if t.HasEstimate {
				comp = fmt.Sprintf("%.1f%%", t.CompliancePercent)
			}
			_, _ = fmt.Fprintf(
				tw,
				"%s\t%s\t%s\t%s\t%s\t%s\n",
				t.Task.Code,
				t.ProjectKey,
				FormatEstimate(t.EstimateMinutes),
				FormatDurationHMS(t.Duration),
				comp,
				t.Task.Title,
			)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}

	return nil
}
