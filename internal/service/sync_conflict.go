package service

import (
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
	case path == "relations.json":
		return resolveRelationsConflict(in)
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
	seen := make(map[string]bool, len(a)+len(b))
	merged := make([]syncRelationFile, 0, len(a)+len(b))
	for _, r := range append(a, b...) {
		k := r.SourceSyncID + "|" + r.TargetSyncID + "|" + string(r.Kind)
		if seen[k] {
			continue
		}
		seen[k] = true
		merged = append(merged, r)
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].SyncID < merged[j].SyncID })
	encoded, err := encodeDeterministicJSON(merged)
	if err != nil {
		return git.ConflictResolution{}, err
	}
	return git.ConflictResolution{Content: encoded}, nil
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
	winner := syncMetaFile{Format: syncSnapshotFormat, SchemaVersion: syncSnapshotSchemaVersion}
	var a, b syncMetaFile
	if in.HasOurs && json.Unmarshal(in.Ours, &a) == nil && a.SchemaVersion > winner.SchemaVersion {
		winner = a
	}
	if in.HasTheirs && json.Unmarshal(in.Theirs, &b) == nil && b.SchemaVersion > winner.SchemaVersion {
		winner = b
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
