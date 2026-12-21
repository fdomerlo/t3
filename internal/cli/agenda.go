package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

func newAgendaCmd(rt *appRuntime) *cobra.Command {
	var (
		dateRaw    string
		projectKey string
		cycleRaw   string
		asJSON     bool
	)

	cmd := &cobra.Command{
		Use:   "agenda",
		Short: "Show daily agenda with planned tasks and chronological timeline",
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

			agenda, err := svcs.agenda.BuildAgenda(cmd.Context(), service.AgendaInput{
				Date:       dateRaw,
				ProjectKey: projectKey,
				CycleID:    cycleID,
				Location:   rt.location,
			})
			if err != nil {
				return err
			}

			if asJSON {
				return writeAgendaJSON(cmd.OutOrStdout(), agenda)
			}
			return writeAgendaTable(cmd.OutOrStdout(), agenda)
		},
	}

	cmd.Flags().StringVar(&dateRaw, "date", "today", "Target date (today|tomorrow|yesterday|+Nd|YYYY-MM-DD)")
	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Filter by project key")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Filter by cycle (active|<id>)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output daily agenda as JSON")

	cmd.AddCommand(newAgendaPlanCmd(rt))
	return cmd
}

func newAgendaPlanCmd(rt *appRuntime) *cobra.Command {
	var target string

	cmd := &cobra.Command{
		Use:     "plan <code|id>...",
		Aliases: []string{"schedule"},
		Short:   "Schedule one or more tasks for today, tomorrow, a date, or clear",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			updated, err := svcs.agenda.PlanTasks(cmd.Context(), args, target)
			if err != nil {
				return err
			}
			for _, task := range updated {
				dueLabel := "unscheduled"
				if task.DueDate != nil {
					dueLabel = domain.FormatDueDate(task.DueDate)
				}
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Planned %s (%s): %s\n", task.Code, dueLabel, task.Title); err != nil {
					return err
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&target, "to", "today", "Target date (today|tomorrow|+Nd|YYYY-MM-DD|none)")
	return cmd
}

type jsonAgendaTask struct {
	Code            string `json:"code"`
	ProjectKey      string `json:"project_key"`
	Title           string `json:"title"`
	Status          string `json:"status"`
	Priority        string `json:"priority"`
	EstimateMinutes int    `json:"estimate_minutes"`
	DueDate         string `json:"due_date,omitempty"`
	Recurrence      string `json:"recurrence,omitempty"`
	TrackedDaySec   int64  `json:"tracked_day_seconds"`
	TrackedTotalSec int64  `json:"tracked_total_seconds"`
}

type jsonAgendaTimelineBlock struct {
	EntryID         int64  `json:"entry_id"`
	TaskCode        string `json:"task_code"`
	TaskTitle       string `json:"task_title"`
	ProjectKey      string `json:"project_key"`
	Start           string `json:"start"`
	End             string `json:"end"`
	DurationSeconds int64  `json:"duration_seconds"`
	Note            string `json:"note,omitempty"`
	Active          bool   `json:"active"`
}

type jsonAgendaCalendarEvent struct {
	UID      string `json:"uid"`
	Summary  string `json:"summary"`
	Location string `json:"location,omitempty"`
	Start    string `json:"start"`
	End      string `json:"end"`
	AllDay   bool   `json:"all_day"`
}

func writeAgendaJSON(w io.Writer, a service.DailyAgenda) error {
	toJSONTasks := func(items []service.AgendaTaskItem) []jsonAgendaTask {
		out := make([]jsonAgendaTask, 0, len(items))
		for _, it := range items {
			out = append(out, jsonAgendaTask{
				Code:            it.Task.Code,
				ProjectKey:      it.ProjectKey,
				Title:           it.Task.Title,
				Status:          string(it.Task.Status),
				Priority:        it.Task.Priority.String(),
				EstimateMinutes: it.Task.EstimateMinutes,
				DueDate:         domain.FormatDueDate(it.Task.DueDate),
				Recurrence:      it.Task.Recurrence,
				TrackedDaySec:   int64(it.TrackedOnDay.Seconds()),
				TrackedTotalSec: int64(it.TrackedTotal.Seconds()),
			})
		}
		return out
	}

	timeline := make([]jsonAgendaTimelineBlock, 0, len(a.Timeline))
	for _, b := range a.Timeline {
		timeline = append(timeline, jsonAgendaTimelineBlock{
			EntryID:         b.EntryID,
			TaskCode:        b.TaskCode,
			TaskTitle:       b.TaskTitle,
			ProjectKey:      b.ProjectKey,
			Start:           b.StartLocal.Format("2006-01-02T15:04:05Z07:00"),
			End:             b.EndLocal.Format("2006-01-02T15:04:05Z07:00"),
			DurationSeconds: int64(b.Duration.Seconds()),
			Note:            b.Note,
			Active:          b.Active,
		})
	}

	completed := make([]string, 0, len(a.CompletedTasks))
	for _, t := range a.CompletedTasks {
		completed = append(completed, t.Code)
	}

	calEvents := make([]jsonAgendaCalendarEvent, 0, len(a.CalendarEvents))
	for _, ev := range a.CalendarEvents {
		calEvents = append(calEvents, jsonAgendaCalendarEvent{
			UID:      ev.UID,
			Summary:  ev.Summary,
			Location: ev.Location,
			Start:    ev.StartLocal.Format("2006-01-02T15:04:05Z07:00"),
			End:      ev.EndLocal.Format("2006-01-02T15:04:05Z07:00"),
			AllDay:   ev.AllDay,
		})
	}

	payload := struct {
		Date                string                    `json:"date"`
		IsToday             bool                      `json:"is_today"`
		PlannedMinutes      int                       `json:"planned_minutes"`
		OverdueMinutes      int                       `json:"overdue_minutes"`
		TrackedDaySeconds   int64                     `json:"tracked_day_seconds"`
		TrackedDayFormatted string                    `json:"tracked_day_formatted"`
		OverdueTasks        []jsonAgendaTask          `json:"overdue_tasks"`
		PlannedTasks        []jsonAgendaTask          `json:"planned_tasks"`
		CompletedCodes      []string                  `json:"completed_codes"`
		Timeline            []jsonAgendaTimelineBlock `json:"timeline"`
		CalendarEvents      []jsonAgendaCalendarEvent `json:"calendar_events,omitempty"`
		CalendarError       string                    `json:"calendar_error,omitempty"`
	}{
		Date:                a.Date.Format("2006-01-02"),
		IsToday:             a.IsToday,
		PlannedMinutes:      a.PlannedMinutes,
		OverdueMinutes:      a.OverdueMinutes,
		TrackedDaySeconds:   int64(a.TrackedOnDay.Seconds()),
		TrackedDayFormatted: service.FormatDurationHMS(a.TrackedOnDay),
		OverdueTasks:        toJSONTasks(a.OverdueTasks),
		PlannedTasks:        toJSONTasks(a.PlannedTasks),
		CompletedCodes:      completed,
		Timeline:            timeline,
		CalendarEvents:      calEvents,
		CalendarError:       a.CalendarError,
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(payload)
}

func writeAgendaTable(w io.Writer, a service.DailyAgenda) error {
	if _, err := fmt.Fprintf(
		w,
		"Agenda (%s)  planned:%s  tracked:%s  overdue:%d  completed:%d\n",
		a.Date.Format("2006-01-02"),
		FormatEstimate(a.PlannedMinutes),
		service.FormatDurationHMS(a.TrackedOnDay),
		len(a.OverdueTasks),
		len(a.CompletedTasks),
	); err != nil {
		return err
	}

	printTaskSection := func(header string, items []service.AgendaTaskItem) error {
		if len(items) == 0 {
			return nil
		}
		if _, err := fmt.Fprintf(w, "\n%s (%d):\n", header, len(items)); err != nil {
			return err
		}
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "CODE\tSTATUS\tPRIO\tEST\tDAY\tRECUR\tTITLE")
		for _, it := range items {
			rec := "-"
			if it.Task.Recurrence != "" {
				rec = it.Task.Recurrence
			}
			_, _ = fmt.Fprintf(
				tw,
				"%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				it.Task.Code,
				it.Task.Status,
				it.Task.Priority.String(),
				FormatEstimate(it.Task.EstimateMinutes),
				service.FormatDurationHMS(it.TrackedOnDay),
				rec,
				it.Task.Title,
			)
		}
		return tw.Flush()
	}

	if err := printTaskSection("Overdue", a.OverdueTasks); err != nil {
		return err
	}
	if len(a.PlannedTasks) == 0 {
		_, _ = fmt.Fprintln(w, "\nPlanned (0): none")
	} else if err := printTaskSection("Planned", a.PlannedTasks); err != nil {
		return err
	}

	if len(a.CalendarEvents) > 0 || a.CalendarError != "" {
		_, _ = fmt.Fprintf(w, "\nCalendar (%d):\n", len(a.CalendarEvents))
		if a.CalendarError != "" {
			_, _ = fmt.Fprintf(w, "  warning: %s\n", a.CalendarError)
		}
		for _, ev := range a.CalendarEvents {
			when := fmt.Sprintf("%s-%s", ev.StartLocal.Format("15:04"), ev.EndLocal.Format("15:04"))
			if ev.AllDay {
				when = "all-day    "
			}
			loc := ""
			if strings.TrimSpace(ev.Location) != "" {
				loc = " · " + ev.Location
			}
			_, _ = fmt.Fprintf(w, "  %s  %s%s\n", when, ev.Summary, loc)
		}
	}

	_, _ = fmt.Fprintf(w, "\nTimeline (%d):\n", len(a.Timeline))
	if len(a.Timeline) == 0 {
		_, _ = fmt.Fprintln(w, "  (no time entries)")
		return nil
	}
	for _, b := range a.Timeline {
		note := ""
		if strings.TrimSpace(b.Note) != "" {
			note = " — " + b.Note
		}
		active := ""
		if b.Active {
			active = " (active)"
		}
		if _, err := fmt.Fprintf(
			w,
			"  %s-%s  [%s]  %s  %s%s%s\n",
			b.StartLocal.Format("15:04"),
			b.EndLocal.Format("15:04"),
			service.FormatDurationHMS(b.Duration),
			b.TaskCode,
			b.TaskTitle,
			active,
			note,
		); err != nil {
			return err
		}
	}
	return nil
}
