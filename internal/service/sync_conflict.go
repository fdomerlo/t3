package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/sync/git"
)

// resolveSyncConflict resolves a Git rebase conflict on known t3 sync files
// deterministically (LWW by updated_at for tasks, structural rules for cycles/projects,
// and sorted union for labels/views).
func resolveSyncConflict(_ context.Context, in git.ConflictInput) (git.ConflictResolution, error) {
	path := strings.TrimSpace(in.Path)

	switch {
	case strings.HasPrefix(path, "tasks/") && strings.HasSuffix(path, ".json"):
		return resolveTaskConflict(in)
	case strings.HasPrefix(path, "cycles/") && strings.HasSuffix(path, ".json"):
		return resolveCycleConflict(in)
	case strings.HasPrefix(path, "projects/") && strings.HasSuffix(path, ".json"):
		return resolveProjectConflict(in)
	case path == "labels.json":
		return resolveLabelsConflict(in)
	case path == "focus_settings.json":
		return resolveFocusSettingsConflict(in)
	case path == "views.json":
		return resolveViewsConflict(in)
	case path == "budgets.json":
		return resolveBudgetsConflict(in)
	case path == "relations.json":
		return resolveRelationsConflict(in)
	case strings.HasPrefix(path, "time_entries/") && strings.HasSuffix(path, ".jsonl"):
		return resolveTimeEntriesJSONLConflict(in)
	case strings.HasPrefix(path, "tombstones/") && strings.HasSuffix(path, ".jsonl"):
		return resolveTombstonesJSONLConflict(in)
	case path == "meta.json":
		return resolveMetaConflict(in)
	case path == ".gitattributes":
		return git.ConflictResolution{Content: []byte("* text=auto eol=lf\n")}, nil
	default:
		return git.ConflictResolution{}, fmt.Errorf("%w: cannot auto-resolve conflict in %s", git.ErrConflict, path)
	}
}

func resolveTaskConflict(in git.ConflictInput) (git.ConflictResolution, error) {
	if !in.HasOurs && !in.HasTheirs {
		return git.ConflictResolution{Delete: true}, nil
	}
	if !in.HasOurs {
		return git.ConflictResolution{Content: in.Theirs}, nil
	}
	if !in.HasTheirs {
		return git.ConflictResolution{Content: in.Ours}, nil
	}

	var ours, theirs syncTaskFile
	if err := json.Unmarshal(in.Ours, &ours); err != nil {
		return git.ConflictResolution{}, fmt.Errorf("%w: parse ours %s: %v", git.ErrConflict, in.Path, err)
	}
	if err := json.Unmarshal(in.Theirs, &theirs); err != nil {
		return git.ConflictResolution{}, fmt.Errorf("%w: parse theirs %s: %v", git.ErrConflict, in.Path, err)
	}

	winner := ours
	if theirs.UpdatedAt.UTC().After(ours.UpdatedAt.UTC()) {
		winner = theirs
	} else if theirs.UpdatedAt.UTC().Equal(ours.UpdatedAt.UTC()) && theirs.Title > ours.Title {
		winner = theirs
	}
	winner.Notes = mergeSyncTaskNotes(ours.Notes, theirs.Notes)

	encoded, err := encodeDeterministicJSON(winner)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
}

func resolveCycleConflict(in git.ConflictInput) (git.ConflictResolution, error) {
	if !in.HasOurs && !in.HasTheirs {
		return git.ConflictResolution{Delete: true}, nil
	}
	if !in.HasOurs {
		return git.ConflictResolution{Content: in.Theirs}, nil
	}
	if !in.HasTheirs {
		return git.ConflictResolution{Content: in.Ours}, nil
	}

	var ours, theirs syncCycleFile
	if err := json.Unmarshal(in.Ours, &ours); err != nil {
		return git.ConflictResolution{}, fmt.Errorf("%w: parse ours %s: %v", git.ErrConflict, in.Path, err)
	}
	if err := json.Unmarshal(in.Theirs, &theirs); err != nil {
		return git.ConflictResolution{}, fmt.Errorf("%w: parse theirs %s: %v", git.ErrConflict, in.Path, err)
	}

	winner := ours
	rank := func(s domain.CycleStatus) int {
		switch s {
		case domain.CycleStatusClosed:
			return 3
		case domain.CycleStatusActive:
			return 2
		default:
			return 1
		}
	}
	if rank(theirs.Status) > rank(ours.Status) {
		winner = theirs
	} else if rank(theirs.Status) == rank(ours.Status) && theirs.EndDate > ours.EndDate {
		winner = theirs
	}

	encoded, err := encodeDeterministicJSON(winner)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
}

func resolveProjectConflict(in git.ConflictInput) (git.ConflictResolution, error) {
	if !in.HasOurs && !in.HasTheirs {
		return git.ConflictResolution{Delete: true}, nil
	}
	if !in.HasOurs {
		return git.ConflictResolution{Content: in.Theirs}, nil
	}
	if !in.HasTheirs {
		return git.ConflictResolution{Content: in.Ours}, nil
	}

	var ours, theirs syncProjectFile
	if err := json.Unmarshal(in.Ours, &ours); err != nil {
		return git.ConflictResolution{}, fmt.Errorf("%w: parse ours %s: %v", git.ErrConflict, in.Path, err)
	}
	if err := json.Unmarshal(in.Theirs, &theirs); err != nil {
		return git.ConflictResolution{}, fmt.Errorf("%w: parse theirs %s: %v", git.ErrConflict, in.Path, err)
	}

	winner := ours
	if ours.Name == ours.Key && theirs.Name != theirs.Key && strings.TrimSpace(theirs.Name) != "" {
		winner = theirs
	} else if len(theirs.Name) > len(ours.Name) {
		winner = theirs
	} else if theirs.Name == ours.Name && !theirs.CreatedAt.IsZero() && (ours.CreatedAt.IsZero() || theirs.CreatedAt.UTC().Before(ours.CreatedAt.UTC())) {
		winner = theirs
	}
	encoded, err := encodeDeterministicJSON(winner)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
}

func resolveLabelsConflict(in git.ConflictInput) (git.ConflictResolution, error) {
	var a, b []string
	if in.HasOurs {
		if err := json.Unmarshal(in.Ours, &a); err != nil {
			return git.ConflictResolution{}, fmt.Errorf("%w: parse ours labels.json: %v", git.ErrConflict, err)
		}
	}
	if in.HasTheirs {
		if err := json.Unmarshal(in.Theirs, &b); err != nil {
			return git.ConflictResolution{}, fmt.Errorf("%w: parse theirs labels.json: %v", git.ErrConflict, err)
		}
	}
	merged := domain.NormalizeLabels(append(a, b...))
	if merged == nil {
		merged = []string{}
	}
	encoded, err := encodeDeterministicJSON(merged)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
}

func mergeSyncTaskNotes(a, b []syncTaskNote) []syncTaskNote {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	seen := make(map[string]syncTaskNote, len(a)+len(b))
	for _, n := range append(append([]syncTaskNote(nil), a...), b...) {
		key := strings.TrimSpace(n.SyncID)
		if key == "" {
			key = fmt.Sprintf("%s|%s|%s|%s", n.CreatedAt.UTC().Format("2006-01-02T15:04:05.000000000Z"), n.Kind, n.Author, n.Body)
		}
		if _, exists := seen[key]; !exists {
			seen[key] = n
		}
	}
	out := make([]syncTaskNote, 0, len(seen))
	for _, n := range seen {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		ci, cj := out[i].CreatedAt.UTC(), out[j].CreatedAt.UTC()
		if !ci.Equal(cj) {
			return ci.Before(cj)
		}
		return out[i].SyncID < out[j].SyncID
	})
	return out
}

func resolveBudgetsConflict(in git.ConflictInput) (git.ConflictResolution, error) {
	var a, b []syncBudgetFile
	if in.HasOurs {
		if err := json.Unmarshal(in.Ours, &a); err != nil {
			return git.ConflictResolution{}, fmt.Errorf("%w: parse ours budgets.json: %v", git.ErrConflict, err)
		}
	}
	if in.HasTheirs {
		if err := json.Unmarshal(in.Theirs, &b); err != nil {
			return git.ConflictResolution{}, fmt.Errorf("%w: parse theirs budgets.json: %v", git.ErrConflict, err)
		}
	}
	byScope := make(map[string]syncBudgetFile, len(a)+len(b))
	for _, bud := range append(a, b...) {
		scope := bud.ProjectKey + "|" + bud.CycleSyncID
		cur, exists := byScope[scope]
		if !exists {
			byScope[scope] = bud
			continue
		}
		if bud.UpdatedAt.UTC().After(cur.UpdatedAt.UTC()) ||
			(bud.UpdatedAt.UTC().Equal(cur.UpdatedAt.UTC()) && bud.SyncID < cur.SyncID) {
			byScope[scope] = bud
		}
	}
	merged := make([]syncBudgetFile, 0, len(byScope))
	for _, bud := range byScope {
		merged = append(merged, bud)
	}
	sort.Slice(merged, func(i, j int) bool {
		if merged[i].ProjectKey != merged[j].ProjectKey {
			return merged[i].ProjectKey < merged[j].ProjectKey
		}
		if merged[i].CycleSyncID != merged[j].CycleSyncID {
			return merged[i].CycleSyncID < merged[j].CycleSyncID
		}
		return merged[i].SyncID < merged[j].SyncID
	})
	encoded, err := encodeDeterministicJSON(merged)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
}

func resolveRelationsConflict(in git.ConflictInput) (git.ConflictResolution, error) {
	var a, b []syncRelationFile
	if in.HasOurs {
		if err := json.Unmarshal(in.Ours, &a); err != nil {
			return git.ConflictResolution{}, fmt.Errorf("%w: parse ours relations.json: %v", git.ErrConflict, err)
		}
	}
	if in.HasTheirs {
		if err := json.Unmarshal(in.Theirs, &b); err != nil {
			return git.ConflictResolution{}, fmt.Errorf("%w: parse theirs relations.json: %v", git.ErrConflict, err)
		}
	}
	byKey := make(map[string]syncRelationFile, len(a)+len(b))
	for _, r := range append(a, b...) {
		if r.Kind == domain.RelationRelated && r.SourceSyncID > r.TargetSyncID {
			r.SourceSyncID, r.TargetSyncID = r.TargetSyncID, r.SourceSyncID
		}
		k := r.SourceSyncID + "|" + r.TargetSyncID + "|" + string(r.Kind)
		cur, exists := byKey[k]
		if !exists {
			byKey[k] = r
			continue
		}
		if r.CreatedAt.UTC().Before(cur.CreatedAt.UTC()) ||
			(r.CreatedAt.UTC().Equal(cur.CreatedAt.UTC()) && r.SyncID < cur.SyncID) {
			byKey[k] = r
		}
	}
	merged := make([]syncRelationFile, 0, len(byKey))
	for _, r := range byKey {
		merged = append(merged, r)
	}
	sort.Slice(merged, func(i, j int) bool {
		if merged[i].SourceSyncID != merged[j].SourceSyncID {
			return merged[i].SourceSyncID < merged[j].SourceSyncID
		}
		if merged[i].TargetSyncID != merged[j].TargetSyncID {
			return merged[i].TargetSyncID < merged[j].TargetSyncID
		}
		if merged[i].Kind != merged[j].Kind {
			return merged[i].Kind < merged[j].Kind
		}
		return merged[i].SyncID < merged[j].SyncID
	})
	encoded, err := encodeDeterministicJSON(merged)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
}

func resolveTimeEntriesJSONLConflict(in git.ConflictInput) (git.ConflictResolution, error) {
	var a, b []syncTimeEntryRecord
	if in.HasOurs {
		recs, err := parseJSONLBytes[syncTimeEntryRecord](in.Ours, "ours "+in.Path)
		if err != nil {
			return git.ConflictResolution{}, err
		}
		a = recs
	}
	if in.HasTheirs {
		recs, err := parseJSONLBytes[syncTimeEntryRecord](in.Theirs, "theirs "+in.Path)
		if err != nil {
			return git.ConflictResolution{}, err
		}
		b = recs
	}
	byID := make(map[string]syncTimeEntryRecord, len(a)+len(b))
	for _, r := range append(a, b...) {
		id := strings.TrimSpace(r.SyncID)
		if id == "" {
			continue
		}
		cur, exists := byID[id]
		if !exists {
			byID[id] = r
			continue
		}
		if r.EndedAt.UTC().After(cur.EndedAt.UTC()) ||
			(r.EndedAt.UTC().Equal(cur.EndedAt.UTC()) && r.StartedAt.UTC().After(cur.StartedAt.UTC())) ||
			(r.EndedAt.UTC().Equal(cur.EndedAt.UTC()) && r.StartedAt.UTC().Equal(cur.StartedAt.UTC()) && r.Note > cur.Note) {
			byID[id] = r
		}
	}
	merged := make([]syncTimeEntryRecord, 0, len(byID))
	for _, r := range byID {
		merged = append(merged, r)
	}
	sort.Slice(merged, func(i, j int) bool {
		si, sj := merged[i].StartedAt.UTC(), merged[j].StartedAt.UTC()
		if !si.Equal(sj) {
			return si.Before(sj)
		}
		return merged[i].SyncID < merged[j].SyncID
	})
	encoded, err := encodeJSONLBytes(merged)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
}

func resolveTombstonesJSONLConflict(in git.ConflictInput) (git.ConflictResolution, error) {
	var a, b []syncTombstoneRecord
	if in.HasOurs {
		recs, err := parseJSONLBytes[syncTombstoneRecord](in.Ours, "ours "+in.Path)
		if err != nil {
			return git.ConflictResolution{}, err
		}
		a = recs
	}
	if in.HasTheirs {
		recs, err := parseJSONLBytes[syncTombstoneRecord](in.Theirs, "theirs "+in.Path)
		if err != nil {
			return git.ConflictResolution{}, err
		}
		b = recs
	}
	byKey := make(map[string]syncTombstoneRecord, len(a)+len(b))
	for _, t := range append(a, b...) {
		k := string(t.EntityType) + "|" + strings.TrimSpace(t.SyncID)
		if strings.TrimSpace(t.SyncID) == "" {
			continue
		}
		cur, exists := byKey[k]
		if !exists || t.DeletedAt.UTC().After(cur.DeletedAt.UTC()) {
			byKey[k] = t
		}
	}
	merged := make([]syncTombstoneRecord, 0, len(byKey))
	for _, t := range byKey {
		merged = append(merged, t)
	}
	sort.Slice(merged, func(i, j int) bool {
		if merged[i].EntityType != merged[j].EntityType {
			return merged[i].EntityType < merged[j].EntityType
		}
		return merged[i].SyncID < merged[j].SyncID
	})
	encoded, err := encodeJSONLBytes(merged)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
}

func parseJSONLBytes[T any](raw []byte, label string) ([]T, error) {
	var out []T
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var item T
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return nil, fmt.Errorf("%w: parse %s: %v", git.ErrConflict, label, err)
		}
		out = append(out, item)
	}
	return out, nil
}

func encodeJSONLBytes[T any](items []T) ([]byte, error) {
	var buf bytes.Buffer
	for _, item := range items {
		line, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

func resolveFocusSettingsConflict(in git.ConflictInput) (git.ConflictResolution, error) {
	if !in.HasOurs && !in.HasTheirs {
		return git.ConflictResolution{Delete: true}, nil
	}
	if !in.HasOurs {
		return git.ConflictResolution{Content: in.Theirs}, nil
	}
	if !in.HasTheirs {
		return git.ConflictResolution{Content: in.Ours}, nil
	}

	var ours, theirs syncFocusSettingsFile
	if err := json.Unmarshal(in.Ours, &ours); err != nil {
		return git.ConflictResolution{}, fmt.Errorf("%w: parse ours focus_settings.json: %v", git.ErrConflict, err)
	}
	if err := json.Unmarshal(in.Theirs, &theirs); err != nil {
		return git.ConflictResolution{}, fmt.Errorf("%w: parse theirs focus_settings.json: %v", git.ErrConflict, err)
	}

	winner := ours
	if theirs.UpdatedAt.UTC().After(ours.UpdatedAt.UTC()) {
		winner = theirs
	} else if theirs.UpdatedAt.UTC().Equal(ours.UpdatedAt.UTC()) && theirs.DailyGoalMinutes > ours.DailyGoalMinutes {
		winner = theirs
	}
	encoded, err := encodeDeterministicJSON(winner)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
}

func resolveViewsConflict(in git.ConflictInput) (git.ConflictResolution, error) {
	var a, b []SyncSavedView
	if in.HasOurs {
		if err := json.Unmarshal(in.Ours, &a); err != nil {
			return git.ConflictResolution{}, fmt.Errorf("%w: parse ours views.json: %v", git.ErrConflict, err)
		}
	}
	if in.HasTheirs {
		if err := json.Unmarshal(in.Theirs, &b); err != nil {
			return git.ConflictResolution{}, fmt.Errorf("%w: parse theirs views.json: %v", git.ErrConflict, err)
		}
	}
	merged := mergeSavedViews(a, b)
	encoded, err := encodeDeterministicJSON(merged)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
}

func resolveMetaConflict(in git.ConflictInput) (git.ConflictResolution, error) {
	var a, b syncMetaFile
	schemaVer := 0
	minCompat := 0

	if in.HasOurs {
		if err := json.Unmarshal(in.Ours, &a); err != nil {
			return git.ConflictResolution{}, fmt.Errorf("%w: parse ours meta.json: %v", git.ErrConflict, err)
		}
		if a.Format != "" && a.Format != syncSnapshotFormat {
			return git.ConflictResolution{}, fmt.Errorf("%w: unsupported sync format %q in ours meta.json", git.ErrConflict, a.Format)
		}
		if a.SchemaVersion > schemaVer {
			schemaVer = a.SchemaVersion
		}
		if a.MinCompatibleVersion > minCompat {
			minCompat = a.MinCompatibleVersion
		}
	}
	if in.HasTheirs {
		if err := json.Unmarshal(in.Theirs, &b); err != nil {
			return git.ConflictResolution{}, fmt.Errorf("%w: parse theirs meta.json: %v", git.ErrConflict, err)
		}
		if b.Format != "" && b.Format != syncSnapshotFormat {
			return git.ConflictResolution{}, fmt.Errorf("%w: unsupported sync format %q in theirs meta.json", git.ErrConflict, b.Format)
		}
		if b.SchemaVersion > schemaVer {
			schemaVer = b.SchemaVersion
		}
		if b.MinCompatibleVersion > minCompat {
			minCompat = b.MinCompatibleVersion
		}
	}
	if schemaVer == 0 {
		schemaVer = syncSnapshotSchemaVersion
	}
	if minCompat == 0 {
		minCompat = 1
	}
	winner := syncMetaFile{
		Format:               syncSnapshotFormat,
		SchemaVersion:        schemaVer,
		MinCompatibleVersion: minCompat,
	}
	encoded, err := encodeDeterministicJSON(winner)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
}

func encodeDeterministicJSON(v any) ([]byte, error) {
	encoded, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}
