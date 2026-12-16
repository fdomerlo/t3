package domain_test

import (
	"errors"
	"regexp"
	"strings"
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

func TestParseDueDateAndClassify(t *testing.T) {
	now := time.Date(2026, 12, 14, 15, 30, 0, 0, time.UTC)
	loc := time.FixedZone("ART", -3*3600) // 12:30 local on the 14th.

	cases := []struct {
		input string
		want  string
	}{
		{"2026-12-20", "2026-12-20"},
		{"today", "2026-12-14"},
		{"hoy", "2026-12-14"},
		{"tomorrow", "2026-12-15"},
		{"+7d", "2026-12-21"},
		{"-1d", "2026-12-13"},
	}
	for _, tc := range cases {
		due, err := domain.ParseDueDate(tc.input, now, loc)
		if err != nil {
			t.Fatalf("ParseDueDate(%q): %v", tc.input, err)
		}
		if got := domain.FormatDueDate(due); got != tc.want {
			t.Fatalf("ParseDueDate(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}

	for _, empty := range []string{"", "none", "-"} {
		due, err := domain.ParseDueDate(empty, now, loc)
		if err != nil || due != nil {
			t.Fatalf("ParseDueDate(%q) expected nil, got %v err=%v", empty, due, err)
		}
	}
	if _, err := domain.ParseDueDate("not-a-date", now, loc); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}

	today := now
	overdue := now.AddDate(0, 0, -2)
	tomorrow := now.AddDate(0, 0, 1)
	far := now.AddDate(0, 0, 30)
	if got := domain.ClassifyDue(&today, now, loc); got != domain.DueStateToday {
		t.Fatalf("expected today, got %v", got)
	}
	if got := domain.ClassifyDue(&overdue, now, loc); got != domain.DueStateOverdue {
		t.Fatalf("expected overdue, got %v", got)
	}
	if got := domain.ClassifyDue(&tomorrow, now, loc); got != domain.DueStateSoon {
		t.Fatalf("expected soon, got %v", got)
	}
	if got := domain.ClassifyDue(&far, now, loc); got != domain.DueStateFuture {
		t.Fatalf("expected future, got %v", got)
	}

	if !domain.DueToday.MatchesDue(&today, domain.StatusTodo, now, loc) {
		t.Fatal("expected today task to match DueToday")
	}
	if domain.DueOverdue.MatchesDue(&overdue, domain.StatusDone, now, loc) {
		t.Fatal("expected done task not to match DueOverdue")
	}
	if !domain.DueOverdue.MatchesDue(&overdue, domain.StatusTodo, now, loc) {
		t.Fatal("expected open overdue task to match DueOverdue")
	}
}

func TestLabelsNormalizationAndValidation(t *testing.T) {
	if got := domain.ParseLabels("Bug, backend,bug,  UI "); len(got) != 3 || got[0] != "backend" || got[1] != "bug" || got[2] != "ui" {
		t.Fatalf("unexpected parsed labels: %#v", got)
	}
	if err := (domain.Label{Name: "Bug"}).Validate(); err != nil {
		t.Fatalf("expected valid label, got %v", err)
	}
	for _, invalid := range []string{"", "with space", "ümlaut", strings.Repeat("a", 40)} {
		if err := (domain.Label{Name: invalid}).Validate(); err == nil {
			t.Fatalf("expected invalid label %q", invalid)
		}
	}
}

func TestRecurrenceParsingAndNextOccurrence(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"none", ""},
		{"daily", "daily"},
		{"1d", "daily"},
		{"diaria", "daily"},
		{"weekdays", "weekdays"},
		{"weekly", "weekly"},
		{"2w", "2w"},
		{"monthly", "monthly"},
		{"3m", "3m"},
	}
	for _, tc := range cases {
		got, err := domain.ParseRecurrence(tc.raw)
		if err != nil {
			t.Fatalf("ParseRecurrence(%q) error: %v", tc.raw, err)
		}
		if got != tc.want {
			t.Fatalf("ParseRecurrence(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	if _, err := domain.ParseRecurrence("yearly"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid recurrence, got %v", err)
	}

	loc := time.UTC
	// Overdue daily task advances from completion date (Dec 15 -> Dec 16).
	oldDue := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	completed := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	next, err := domain.NextOccurrenceDate("daily", completed, &oldDue, loc)
	if err != nil || next.Format(time.DateOnly) != "2026-12-16" {
		t.Fatalf("expected 2026-12-16, got %v err=%v", next, err)
	}

	// Friday -> weekdays advances to Monday.
	fri := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	nextWeekday, err := domain.NextOccurrenceDate("weekdays", fri, nil, loc)
	if err != nil || nextWeekday.Format(time.DateOnly) != "2026-12-21" {
		t.Fatalf("expected Monday 2026-12-21, got %v err=%v", nextWeekday, err)
	}

	// Jan 31 + 1m clamps to Feb 28.
	jan31 := time.Date(2027, 1, 31, 12, 0, 0, 0, time.UTC)
	nextMonth, err := domain.NextOccurrenceDate("monthly", jan31, nil, loc)
	if err != nil || nextMonth.Format(time.DateOnly) != "2027-02-28" {
		t.Fatalf("expected 2027-02-28, got %v err=%v", nextMonth, err)
	}
}

func TestSyncIDAndTombstoneValidation(t *testing.T) {
	uuidV4Re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := make(map[string]bool)
	for range 64 {
		id := domain.NewSyncID()
		if !uuidV4Re.MatchString(id) {
			t.Fatalf("expected UUIDv4 sync_id, got %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate sync_id generated: %q", id)
		}
		seen[id] = true
	}

	for _, raw := range []string{"TASK", "project"} {
		if _, err := domain.ParseSyncEntityType(raw); err != nil {
			t.Fatalf("expected valid entity type %q, got %v", raw, err)
		}
	}
	if _, err := domain.ParseSyncEntityType("unknown"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for unknown entity type, got %v", err)
	}
	if err := (domain.Tombstone{EntityType: domain.SyncEntityTask, SyncID: "abc"}).Validate(); err != nil {
		t.Fatalf("expected valid tombstone, got %v", err)
	}
	if err := (domain.Tombstone{EntityType: domain.SyncEntityTask, SyncID: "  "}).Validate(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty tombstone sync_id, got %v", err)
	}
}

func TestNoteKindAndTaskNoteValidation(t *testing.T) {
	for _, raw := range []string{"note", "DECISION", " blocker ", "Handoff"} {
		kind, err := domain.ParseNoteKind(raw)
		if err != nil {
			t.Fatalf("expected valid note kind %q, got %v", raw, err)
		}
		if !kind.Valid() {
			t.Fatalf("expected parsed kind %q to be valid", kind)
		}
	}
	for _, bad := range []string{"", "   ", "comment", "warning"} {
		if _, err := domain.ParseNoteKind(bad); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for kind %q, got %v", bad, err)
		}
	}

	valid := domain.TaskNote{
		TaskID: 1,
		Kind:   domain.NoteKindDecision,
		Author: "antigravity",
		Body:   "Use Body field across layers",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid TaskNote, got %v", err)
	}

	badTask := valid
	badTask.TaskID = 0
	if err := badTask.Validate(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for non-positive TaskID, got %v", err)
	}

	badKind := valid
	badKind.Kind = domain.NoteKind("other")
	if err := badKind.Validate(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid Kind, got %v", err)
	}

	badBody := valid
	badBody.Body = "   \n\t "
	if err := badBody.Validate(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty Body, got %v", err)
	}
}
