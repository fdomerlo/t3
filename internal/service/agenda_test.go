package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
)

func TestAgendaServiceTimelineAndPlanning(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	loc := time.FixedZone("ART", -3*3600)
	// 2026-12-15 11:00 ART = 14:00 UTC
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock), service.WithTaskLocation(loc))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))
	agendaSvc := service.NewAgendaService(store, store, store, store, service.WithAgendaClock(clock), service.WithAgendaLocation(loc))

	yesterday := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

	tOverdue, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:           "Overdue fix",
		Priority:        domain.PriorityUrgent,
		EstimateMinutes: 30,
		DueDate:         &yesterday,
	})
	if err != nil {
		t.Fatalf("create overdue: %v", err)
	}
	tToday, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:           "Today feature",
		Priority:        domain.PriorityHigh,
		EstimateMinutes: 60,
		DueDate:         &today,
	})
	if err != nil {
		t.Fatalf("create today task: %v", err)
	}
	tUnscheduled, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:           "Backlog candidate",
		EstimateMinutes: 45,
	})
	if err != nil {
		t.Fatalf("create unscheduled: %v", err)
	}

	// Log 45m manual block on Today feature and start an active timer for 15m.
	if _, err := timerSvc.CreateManualTimeEntry(ctx, tToday.Code, 45*time.Minute, "deep work"); err != nil {
		t.Fatalf("manual log: %v", err)
	}
	if _, err := timerSvc.StartTimer(ctx, tOverdue.Code, "hotfix"); err != nil {
		t.Fatalf("start timer: %v", err)
	}
	now = now.Add(15 * time.Minute)

	agenda, err := agendaSvc.BuildAgenda(ctx, service.AgendaInput{Date: "today"})
	if err != nil {
		t.Fatalf("BuildAgenda today: %v", err)
	}
	if !agenda.IsToday || agenda.PlannedMinutes != 60 || agenda.OverdueMinutes != 30 {
		t.Fatalf("unexpected agenda minutes: %+v", agenda)
	}
	if agenda.TrackedOnDay != 60*time.Minute {
		t.Fatalf("expected 60m tracked today, got %v", agenda.TrackedOnDay)
	}
	if len(agenda.OverdueTasks) != 1 || agenda.OverdueTasks[0].Task.ID != tOverdue.ID {
		t.Fatalf("expected 1 overdue task, got %+v", agenda.OverdueTasks)
	}
	if len(agenda.PlannedTasks) != 1 || agenda.PlannedTasks[0].Task.ID != tToday.ID {
		t.Fatalf("expected 1 planned task, got %+v", agenda.PlannedTasks)
	}
	if len(agenda.UnscheduledTasks) != 1 || agenda.UnscheduledTasks[0].Task.ID != tUnscheduled.ID {
		t.Fatalf("expected 1 unscheduled task, got %+v", agenda.UnscheduledTasks)
	}
	if len(agenda.Timeline) != 2 || !agenda.Timeline[1].Active {
		t.Fatalf("expected 2 timeline blocks with active timer last, got %+v", agenda.Timeline)
	}

	// Move unscheduled task to tomorrow, verify tomorrow's agenda includes it and excludes today/overdue noise.
	if _, err := agendaSvc.PlanTasks(ctx, []string{tUnscheduled.Code}, "tomorrow"); err != nil {
		t.Fatalf("PlanTasks tomorrow: %v", err)
	}
	tomorrowAgenda, err := agendaSvc.BuildAgenda(ctx, service.AgendaInput{Date: "tomorrow"})
	if err != nil {
		t.Fatalf("BuildAgenda tomorrow: %v", err)
	}
	if tomorrowAgenda.IsToday || len(tomorrowAgenda.OverdueTasks) != 0 || len(tomorrowAgenda.PlannedTasks) != 1 || tomorrowAgenda.PlannedTasks[0].Task.Code != tUnscheduled.Code {
		t.Fatalf("unexpected tomorrow agenda: %+v", tomorrowAgenda)
	}

	// Unschedule with "none".
	unplanned, err := agendaSvc.PlanTasks(ctx, []string{tUnscheduled.Code}, "none")
	if err != nil || len(unplanned) != 1 || unplanned[0].DueDate != nil {
		t.Fatalf("expected cleared due date, got %+v err=%v", unplanned, err)
	}
}

type fakeCalendarProvider struct {
	events []service.CalendarEvent
	err    error
}

func (f fakeCalendarProvider) ListCalendarEvents(context.Context, time.Time, time.Time) ([]service.CalendarEvent, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.events, nil
}

func TestAgendaServiceCalendarEventsAndGracefulError(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	loc := time.FixedZone("ART", -3*3600)
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	// 1. Events localized into agenda location.
	evStart := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	evEnd := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	svcOK := service.NewAgendaService(
		store, store, store, store,
		service.WithAgendaClock(clock),
		service.WithAgendaLocation(loc),
		service.WithAgendaCalendarProvider(fakeCalendarProvider{
			events: []service.CalendarEvent{{
				UID:        "e1",
				Summary:    "Architecture sync",
				Location:   "Room A",
				StartLocal: evStart,
				EndLocal:   evEnd,
			}},
		}),
	)
	ag, err := svcOK.BuildAgenda(ctx, service.AgendaInput{Date: "today"})
	if err != nil {
		t.Fatalf("BuildAgenda ok: %v", err)
	}
	if ag.CalendarError != "" || len(ag.CalendarEvents) != 1 {
		t.Fatalf("expected 1 calendar event without error, got events=%+v err=%q", ag.CalendarEvents, ag.CalendarError)
	}
	if ag.CalendarEvents[0].StartLocal.Hour() != 12 || ag.CalendarEvents[0].EndLocal.Hour() != 13 {
		t.Fatalf("expected UTC 15:00-16:00 converted to ART 12:00-13:00, got %s-%s", ag.CalendarEvents[0].StartLocal, ag.CalendarEvents[0].EndLocal)
	}

	// 2. Provider error degrades gracefully instead of failing local agenda.
	svcErr := service.NewAgendaService(
		store, store, store, store,
		service.WithAgendaClock(clock),
		service.WithAgendaLocation(loc),
		service.WithAgendaCalendarProvider(fakeCalendarProvider{err: errors.New("caldav timeout")}),
	)
	agErr, err := svcErr.BuildAgenda(ctx, service.AgendaInput{Date: "today"})
	if err != nil {
		t.Fatalf("expected graceful fallback, got error: %v", err)
	}
	if agErr.CalendarError != "caldav timeout" {
		t.Fatalf("expected CalendarError='caldav timeout', got %q", agErr.CalendarError)
	}

	// 3. Tomorrow's UTC all-day event must not bleed into today's agenda in UTC-3.
	svcAllDay := service.NewAgendaService(
		store, store, store, store,
		service.WithAgendaClock(clock),
		service.WithAgendaLocation(loc),
		service.WithAgendaCalendarProvider(fakeCalendarProvider{
			events: []service.CalendarEvent{
				{
					UID:        "today",
					Summary:    "Today All Day",
					StartLocal: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
					EndLocal:   time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC),
					AllDay:     true,
				},
				{
					UID:        "tomorrow",
					Summary:    "Tomorrow All Day",
					StartLocal: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC),
					EndLocal:   time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC),
					AllDay:     true,
				},
			},
		}),
	)
	agAllDay, err := svcAllDay.BuildAgenda(ctx, service.AgendaInput{Date: "today"})
	if err != nil {
		t.Fatalf("BuildAgenda all-day: %v", err)
	}
	if len(agAllDay.CalendarEvents) != 1 || agAllDay.CalendarEvents[0].UID != "today" {
		t.Fatalf("expected only today's all-day event, got %+v", agAllDay.CalendarEvents)
	}

	// 4. Context cancellation propagates instead of being swallowed into CalendarError.
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := svcAllDay.BuildAgenda(canceledCtx, service.AgendaInput{Date: "today"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled propagated, got %v", err)
	}
}
