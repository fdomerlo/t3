package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

func TestParseTaskStatus(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    domain.TaskStatus
		wantErr bool
	}{
		{name: "backlog", input: "backlog", want: domain.StatusBacklog},
		{name: "todo trimmed uppercase", input: "  TODO  ", want: domain.StatusTodo},
		{name: "in_progress", input: "in_progress", want: domain.StatusInProgress},
		{name: "in-progress alias", input: "in-progress", want: domain.StatusInProgress},
		{name: "done", input: "done", want: domain.StatusDone},
		{name: "canceled", input: "canceled", want: domain.StatusCanceled},
		{name: "unknown", input: "blocked", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := domain.ParseTaskStatus(tc.input)
			if tc.wantErr {
				if !errors.Is(err, domain.ErrInvalidInput) {
					t.Fatalf("expected ErrInvalidInput, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestShouldAutoTransitionOnStart(t *testing.T) {
	if !domain.StatusBacklog.ShouldAutoTransitionOnStart() {
		t.Fatal("expected backlog to auto-transition")
	}
	if !domain.StatusTodo.ShouldAutoTransitionOnStart() {
		t.Fatal("expected todo to auto-transition")
	}
	for _, s := range []domain.TaskStatus{domain.StatusInProgress, domain.StatusDone, domain.StatusCanceled} {
		if s.ShouldAutoTransitionOnStart() {
			t.Fatalf("expected %q not to auto-transition", s)
		}
	}
}

func TestParsePriority(t *testing.T) {
	tests := []struct {
		input   string
		want    domain.Priority
		wantErr bool
	}{
		{input: "0", want: domain.PriorityNone},
		{input: "none", want: domain.PriorityNone},
		{input: "1", want: domain.PriorityLow},
		{input: "LOW", want: domain.PriorityLow},
		{input: "2", want: domain.PriorityMedium},
		{input: "medium", want: domain.PriorityMedium},
		{input: "3", want: domain.PriorityHigh},
		{input: "high", want: domain.PriorityHigh},
		{input: "4", want: domain.PriorityUrgent},
		{input: "urgent", want: domain.PriorityUrgent},
		{input: "5", wantErr: true},
		{input: "critical", wantErr: true},
	}

	for _, tc := range tests {
		got, err := domain.ParsePriority(tc.input)
		if tc.wantErr {
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("input %q: expected ErrInvalidInput, got %v", tc.input, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("input %q: unexpected error: %v", tc.input, err)
		}
		if got != tc.want {
			t.Fatalf("input %q: got %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestEntityValidation(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

	if err := (domain.Project{Key: "core", Name: "Core"}).Validate(); err != nil {
		t.Fatalf("expected valid project, got %v", err)
	}
	if err := (domain.Project{Key: "AB", Name: "Short"}).Validate(); err != nil {
		t.Fatalf("expected 2-char key valid, got %v", err)
	}
	if err := (domain.Project{Key: "A1234567", Name: "Eight"}).Validate(); err != nil {
		t.Fatalf("expected 8-char alphanumeric key valid, got %v", err)
	}
	for _, badKey := range []string{"A", "ABCDEFGHI", "1BAD", "AB_CD", "AB-CD"} {
		if err := (domain.Project{Key: badKey, Name: "Bad"}).Validate(); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected invalid project key error for %q, got %v", badKey, err)
		}
	}
	if err := (domain.Project{Key: "OPS", Name: "  "}).Validate(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid project name error, got %v", err)
	}

	if err := (domain.Task{
		ProjectID:       1,
		Title:           "Implement SQLite store",
		Status:          domain.StatusTodo,
		Priority:        domain.PriorityMedium,
		EstimateMinutes: 30,
	}).Validate(); err != nil {
		t.Fatalf("expected valid task, got %v", err)
	}
	if err := (domain.Task{
		ProjectID:       1,
		Title:           "   ",
		Status:          domain.StatusTodo,
		Priority:        domain.PriorityNone,
		EstimateMinutes: 0,
	}).Validate(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid task title error, got %v", err)
	}
	if err := (domain.Task{
		ProjectID:       1,
		Title:           "Negative est",
		Status:          domain.StatusTodo,
		Priority:        domain.PriorityNone,
		EstimateMinutes: -1,
	}).Validate(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected negative estimate error, got %v", err)
	}

	before := now.Add(-time.Minute)
	if err := (domain.TimeEntry{
		TaskID:    1,
		StartedAt: now,
		EndedAt:   &before,
	}).Validate(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ended_at before started_at error, got %v", err)
	}
}

func TestTimeEntryDuration(t *testing.T) {
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	active := domain.TimeEntry{TaskID: 1, StartedAt: start}

	if !active.IsActive() {
		t.Fatal("expected active entry")
	}
	if got := active.Duration(start.Add(24*time.Minute + 15*time.Second)); got != 24*time.Minute+15*time.Second {
		t.Fatalf("got duration %v, want 24m15s", got)
	}
	if got := active.Duration(start.Add(-5 * time.Second)); got != 0 {
		t.Fatalf("expected negative duration clamped to 0, got %v", got)
	}

	end := start.Add(10 * time.Minute)
	closed := domain.TimeEntry{TaskID: 1, StartedAt: start, EndedAt: &end}
	if closed.IsActive() {
		t.Fatal("expected closed entry")
	}
	if got := closed.Duration(start.Add(time.Hour)); got != 10*time.Minute {
		t.Fatalf("got closed duration %v, want 10m", got)
	}
}

func TestNextWorkflowStatusAndPriority(t *testing.T) {
	if got := domain.StatusBacklog.NextWorkflowStatus(); got != domain.StatusTodo {
		t.Fatalf("backlog next = %q, want todo", got)
	}
	if got := domain.StatusTodo.NextWorkflowStatus(); got != domain.StatusInProgress {
		t.Fatalf("todo next = %q, want in_progress", got)
	}
	if got := domain.StatusInProgress.NextWorkflowStatus(); got != domain.StatusDone {
		t.Fatalf("in_progress next = %q, want done", got)
	}
	if got := domain.StatusDone.NextWorkflowStatus(); got != domain.StatusBacklog {
		t.Fatalf("done next = %q, want backlog", got)
	}
	if got := domain.StatusCanceled.NextWorkflowStatus(); got != domain.StatusBacklog {
		t.Fatalf("canceled next = %q, want backlog", got)
	}

	if got := domain.PriorityNone.NextPriority(); got != domain.PriorityLow {
		t.Fatalf("none next = %v, want low", got)
	}
	if got := domain.PriorityLow.NextPriority(); got != domain.PriorityMedium {
		t.Fatalf("low next = %v, want medium", got)
	}
	if got := domain.PriorityMedium.NextPriority(); got != domain.PriorityHigh {
		t.Fatalf("medium next = %v, want high", got)
	}
	if got := domain.PriorityHigh.NextPriority(); got != domain.PriorityUrgent {
		t.Fatalf("high next = %v, want urgent", got)
	}
	if got := domain.PriorityUrgent.NextPriority(); got != domain.PriorityNone {
		t.Fatalf("urgent next = %v, want none", got)
	}
}
