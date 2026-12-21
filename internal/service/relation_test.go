package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
)

func TestRelationServiceBlockedByRelatedCyclesAndSummary(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "rel.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	taskSvc := NewTaskService(store, store, store, WithTaskClock(func() time.Time { return now }))
	svc := NewRelationService(store, store, WithRelationClock(func() time.Time { return now }))

	mk := func(title string) domain.Task {
		t.Helper()
		task, err := taskSvc.CreateTask(ctx, CreateTaskInput{Title: title, ProjectKey: "INBOX"})
		if err != nil {
			t.Fatalf("CreateTask %s: %v", title, err)
		}
		return task
	}
	a, b, c := mk("A"), mk("B"), mk("C")

	// A blocked_by B (B open -> blocking).
	item, err := svc.Add(ctx, a.Code, "blocked_by", b.Code)
	if err != nil || !item.IsBlocking {
		t.Fatalf("Add blocked_by: %+v err=%v", item, err)
	}
	// Duplicate rejected.
	if _, err := svc.Add(ctx, a.Code, "blocked-by", b.Code); !errors.Is(err, domain.ErrRelationExists) {
		t.Fatalf("expected ErrRelationExists, got %v", err)
	}
	// Self-link and direct/transitive cycles rejected.
	if _, err := svc.Add(ctx, a.Code, "related", a.Code); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected self-link rejection, got %v", err)
	}
	if _, err := svc.Add(ctx, b.Code, "blocked_by", a.Code); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected direct cycle rejection, got %v", err)
	}
	if _, err := svc.Add(ctx, b.Code, "blocked_by", c.Code); err != nil {
		t.Fatalf("Add B blocked_by C: %v", err)
	}
	if _, err := svc.Add(ctx, c.Code, "blocked_by", a.Code); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected transitive cycle rejection, got %v", err)
	}
	// Related is symmetric and normalized regardless of argument order.
	if _, err := svc.Add(ctx, c.Code, "related", a.Code); err != nil {
		t.Fatalf("Add related: %v", err)
	}
	if _, err := svc.Add(ctx, a.Code, "related", c.Code); !errors.Is(err, domain.ErrRelationExists) {
		t.Fatalf("expected symmetric related duplicate, got %v", err)
	}

	items, err := svc.List(ctx, b.Code)
	if err != nil || len(items) != 2 {
		t.Fatalf("List B: %+v err=%v", items, err)
	}
	if items[0].Direction != "blocked_by" || items[0].OtherCode != c.Code || items[1].Direction != "blocks" || items[1].OtherCode != a.Code {
		t.Fatalf("unexpected B relations: %+v", items)
	}

	sums, err := svc.SummaryByTask(ctx)
	if err != nil {
		t.Fatalf("SummaryByTask: %v", err)
	}
	if sums[a.ID].OpenBlockedBy != 1 || sums[a.ID].Related != 1 || sums[b.ID].Blocks != 1 || sums[b.ID].OpenBlockedBy != 1 {
		t.Fatalf("unexpected summaries: %+v", sums)
	}

	// Completing the blocker clears the open-blocker count.
	done := domain.StatusDone
	if _, err := taskSvc.BatchUpdate(ctx, BatchUpdateInput{Refs: []string{b.Code}, Status: &done}); err != nil {
		t.Fatalf("BatchUpdate: %v", err)
	}
	sums, _ = svc.SummaryByTask(ctx)
	if sums[a.ID].OpenBlockedBy != 0 || sums[a.ID].TotalBlockedBy != 1 {
		t.Fatalf("expected blocker resolved, got %+v", sums[a.ID])
	}

	// Remove + not found.
	if err := svc.Remove(ctx, a.Code, "blocked_by", b.Code); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if err := svc.Remove(ctx, a.Code, "blocked_by", b.Code); !errors.Is(err, domain.ErrRelationNotFound) {
		t.Fatalf("expected ErrRelationNotFound, got %v", err)
	}
}

func TestRelationsRoundTripThroughExportImport(t *testing.T) {
	ctx := context.Background()
	open := func(name string) *sqlite.Store {
		s, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), name))
		if err != nil {
			t.Fatalf("Open %s: %v", name, err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	src, dst := open("src.db"), open("dst.db")

	taskSvc := NewTaskService(src, src, src)
	a, _ := taskSvc.CreateTask(ctx, CreateTaskInput{Title: "A", ProjectKey: "INBOX"})
	b, _ := taskSvc.CreateTask(ctx, CreateTaskInput{Title: "B", ProjectKey: "INBOX"})
	if _, err := NewRelationService(src, src).Add(ctx, a.Code, "blocked_by", b.Code); err != nil {
		t.Fatalf("Add: %v", err)
	}

	exp := NewTransferService(src, src, src, src, WithTransferRelationRepository(src))
	bundle, data, err := exp.Export(ctx, ExportInput{Format: FormatJSON})
	if err != nil || len(bundle.Relations) != 1 {
		t.Fatalf("Export relations=%d err=%v", len(bundle.Relations), err)
	}

	imp := NewTransferService(dst, dst, dst, dst, WithTransferRelationRepository(dst))
	for i := 0; i < 2; i++ { // idempotent re-import
		if _, err := imp.Import(ctx, ImportInput{Format: FormatJSON, Data: data, OnConflict: ConflictUpdate}); err != nil {
			t.Fatalf("Import #%d: %v", i, err)
		}
	}
	rels, err := dst.ListAllRelations(ctx)
	if err != nil || len(rels) != 1 || rels[0].Kind != domain.RelationBlockedBy {
		t.Fatalf("expected 1 imported relation, got %+v err=%v", rels, err)
	}
}

func TestRelationRelatedCanonicalOrderAndRemove(t *testing.T) {
	ctx := context.Background()
	s, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "rel.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	taskSvc := NewTaskService(s, s, s)
	t1, _ := taskSvc.CreateTask(ctx, CreateTaskInput{Title: "First"})
	t2, _ := taskSvc.CreateTask(ctx, CreateTaskInput{Title: "Second"})
	relSvc := NewRelationService(s, s)

	// Add with higher ID first (t2 -> t1): returned SourceCode/TargetCode must match canonical DB order (t1 -> t2).
	added, err := relSvc.Add(ctx, t2.Code, "related", t1.Code)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if added.SourceCode != t1.Code || added.TargetCode != t2.Code {
		t.Fatalf("expected canonical order %s -> %s, got %s -> %s", t1.Code, t2.Code, added.SourceCode, added.TargetCode)
	}
	// Remove with reversed order also succeeds.
	if err := relSvc.Remove(ctx, t2.Code, "related", t1.Code); err != nil {
		t.Fatalf("Remove reversed: %v", err)
	}
}
