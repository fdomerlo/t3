package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/sync/git"
)

func TestResolveSyncConflictHardening(t *testing.T) {
	ctx := context.Background()
	t1 := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)

	// 1. Task conflict merges concurrent notes by SyncID.
	oursTask, _ := json.Marshal(syncTaskFile{
		SyncID:    "task-1",
		Title:     "Old title",
		UpdatedAt: t1,
		Notes: []syncTaskNote{
			{SyncID: "n-1", Kind: domain.NoteKindNote, Author: "a", Body: "From A", CreatedAt: t1},
		},
	})
	theirsTask, _ := json.Marshal(syncTaskFile{
		SyncID:    "task-1",
		Title:     "New title",
		UpdatedAt: t2,
		Notes: []syncTaskNote{
			{SyncID: "n-2", Kind: domain.NoteKindDecision, Author: "b", Body: "From B", CreatedAt: t2},
		},
	})
	resTask, err := resolveSyncConflict(ctx, git.ConflictInput{Path: "tasks/task-1.json", HasOurs: true, Ours: oursTask, HasTheirs: true, Theirs: theirsTask})
	if err != nil {
		t.Fatalf("resolveTaskConflict: %v", err)
	}
	var mergedTask syncTaskFile
	if err := json.Unmarshal(resTask.Content, &mergedTask); err != nil {
		t.Fatalf("unmarshal merged task: %v", err)
	}
	if mergedTask.Title != "New title" || len(mergedTask.Notes) != 2 {
		t.Fatalf("expected winning title + 2 merged notes, got %+v", mergedTask)
	}

	// 2. budgets.json LWW by scope.
	oursBud, _ := json.Marshal([]syncBudgetFile{{SyncID: "b1", ProjectKey: "INBOX", TargetMinutes: 100, UpdatedAt: t1}})
	theirsBud, _ := json.Marshal([]syncBudgetFile{{SyncID: "b2", ProjectKey: "INBOX", TargetMinutes: 200, UpdatedAt: t2}})
	resBud, err := resolveSyncConflict(ctx, git.ConflictInput{Path: "budgets.json", HasOurs: true, Ours: oursBud, HasTheirs: true, Theirs: theirsBud})
	if err != nil {
		t.Fatalf("resolveBudgetsConflict: %v", err)
	}
	var mergedBuds []syncBudgetFile
	if err := json.Unmarshal(resBud.Content, &mergedBuds); err != nil || len(mergedBuds) != 1 || mergedBuds[0].TargetMinutes != 200 {
		t.Fatalf("unexpected merged budgets: %+v err=%v", mergedBuds, err)
	}

	// 3. relations.json canonicalizes reversed 'related' pairs by SyncID.
	oursRel, _ := json.Marshal([]syncRelationFile{{SyncID: "r1", SourceSyncID: "b", TargetSyncID: "a", Kind: domain.RelationRelated, CreatedAt: t1}})
	theirsRel, _ := json.Marshal([]syncRelationFile{{SyncID: "r2", SourceSyncID: "a", TargetSyncID: "b", Kind: domain.RelationRelated, CreatedAt: t2}})
	resRel, err := resolveSyncConflict(ctx, git.ConflictInput{Path: "relations.json", HasOurs: true, Ours: oursRel, HasTheirs: true, Theirs: theirsRel})
	if err != nil {
		t.Fatalf("resolveRelationsConflict: %v", err)
	}
	var mergedRels []syncRelationFile
	if err := json.Unmarshal(resRel.Content, &mergedRels); err != nil || len(mergedRels) != 1 || mergedRels[0].SourceSyncID != "a" || mergedRels[0].TargetSyncID != "b" {
		t.Fatalf("unexpected merged relations: %+v err=%v", mergedRels, err)
	}

	// 4. meta.json preserves MinCompatibleVersion and rejects invalid JSON.
	metaOurs := []byte(`{"format":"t3-git-sync","schema_version":3,"min_compatible_version":1}`)
	metaTheirs := []byte(`{"format":"t3-git-sync","schema_version":3,"min_compatible_version":2}`)
	resMeta, err := resolveSyncConflict(ctx, git.ConflictInput{Path: "meta.json", HasOurs: true, Ours: metaOurs, HasTheirs: true, Theirs: metaTheirs})
	if err != nil {
		t.Fatalf("resolveMetaConflict: %v", err)
	}
	var mergedMeta syncMetaFile
	if err := json.Unmarshal(resMeta.Content, &mergedMeta); err != nil || mergedMeta.SchemaVersion != 3 || mergedMeta.MinCompatibleVersion != 2 {
		t.Fatalf("unexpected merged meta: %+v err=%v", mergedMeta, err)
	}
	if _, err := resolveSyncConflict(ctx, git.ConflictInput{Path: "meta.json", HasOurs: true, Ours: []byte("{bad"), HasTheirs: true, Theirs: metaTheirs}); !errors.Is(err, git.ErrConflict) {
		t.Fatalf("expected ErrConflict for corrupt meta.json, got %v", err)
	}

	// 5. time_entries/*.jsonl and tombstones/*.jsonl merge deterministically.
	e1, _ := json.Marshal(syncTimeEntryRecord{SyncID: "e1", DeviceID: "devA", TaskSyncID: "t1", StartedAt: t1, EndedAt: t2, Note: "a"})
	e2, _ := json.Marshal(syncTimeEntryRecord{SyncID: "e2", DeviceID: "devA", TaskSyncID: "t1", StartedAt: t2, EndedAt: t2.Add(time.Minute), Note: "b"})
	resEntries, err := resolveSyncConflict(ctx, git.ConflictInput{
		Path: "time_entries/devA.jsonl", HasOurs: true, Ours: append(e1, '\n'), HasTheirs: true, Theirs: append(e2, '\n'),
	})
	if err != nil {
		t.Fatalf("resolveTimeEntriesJSONLConflict: %v", err)
	}
	if strings.Count(strings.TrimSpace(string(resEntries.Content)), "\n") != 1 {
		t.Fatalf("expected 2 merged JSONL time entries, got %q", string(resEntries.Content))
	}

	tb1, _ := json.Marshal(syncTombstoneRecord{EntityType: domain.SyncEntityTask, SyncID: "t1", DeletedAt: t1})
	tb2, _ := json.Marshal(syncTombstoneRecord{EntityType: domain.SyncEntityTask, SyncID: "t1", DeletedAt: t2})
	resTombs, err := resolveSyncConflict(ctx, git.ConflictInput{
		Path: "tombstones/devA.jsonl", HasOurs: true, Ours: append(tb1, '\n'), HasTheirs: true, Theirs: append(tb2, '\n'),
	})
	if err != nil {
		t.Fatalf("resolveTombstonesJSONLConflict: %v", err)
	}
	if !strings.Contains(string(resTombs.Content), t2.Format(time.RFC3339)) {
		t.Fatalf("expected newer tombstone timestamp kept, got %q", string(resTombs.Content))
	}
}
