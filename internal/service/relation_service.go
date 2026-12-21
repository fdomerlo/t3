package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

// TaskRelationItem is a resolved relation from the perspective of a specific task.
type TaskRelationItem struct {
	ID          int64               `json:"id"`
	SyncID      string              `json:"sync_id,omitempty"`
	Kind        domain.RelationKind `json:"kind"`
	Direction   string              `json:"direction"` // "blocked_by", "blocks", or "related"
	SourceCode  string              `json:"source_code"`
	TargetCode  string              `json:"target_code"`
	OtherTaskID int64               `json:"other_task_id"`
	OtherCode   string              `json:"other_code"`
	OtherTitle  string              `json:"other_title"`
	OtherStatus string              `json:"other_status"`
	IsBlocking  bool                `json:"is_blocking,omitempty"`
	CreatedAt   time.Time           `json:"created_at"`
}

// TaskRelationSummary aggregates relation counts for a task in list views.
type TaskRelationSummary struct {
	OpenBlockedBy  int
	TotalBlockedBy int
	Blocks         int
	Related        int
}

type RelationService struct {
	relations domain.TaskRelationRepository
	tasks     domain.TaskRepository
	now       Clock
}

type RelationOption func(*RelationService)

func WithRelationClock(clock Clock) RelationOption {
	return func(s *RelationService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func NewRelationService(
	relations domain.TaskRelationRepository,
	tasks domain.TaskRepository,
	opts ...RelationOption,
) *RelationService {
	svc := &RelationService{
		relations: relations,
		tasks:     tasks,
		now:       defaultClock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

// Add creates a blocked_by or related link between sourceRef and targetRef.
// For blocked_by, sourceRef is blocked by targetRef. Cycles are rejected.
func (s *RelationService) Add(ctx context.Context, sourceRef string, kindRaw string, targetRef string) (TaskRelationItem, error) {
	kind, err := domain.ParseRelationKind(kindRaw)
	if err != nil {
		return TaskRelationItem{}, err
	}
	src, err := resolveTaskRef(ctx, s.tasks, sourceRef)
	if err != nil {
		return TaskRelationItem{}, err
	}
	tgt, err := resolveTaskRef(ctx, s.tasks, targetRef)
	if err != nil {
		return TaskRelationItem{}, err
	}
	if src.ID == tgt.ID {
		return TaskRelationItem{}, fmt.Errorf("%w: task %s cannot relate to itself", domain.ErrInvalidInput, src.Code)
	}

	if kind == domain.RelationBlockedBy {
		all, err := s.relations.ListAllRelations(ctx)
		if err != nil {
			return TaskRelationItem{}, err
		}
		if createsBlockedByCycle(all, src.ID, tgt.ID) {
			return TaskRelationItem{}, fmt.Errorf("%w: adding %s blocked_by %s would create a dependency cycle", domain.ErrInvalidInput, src.Code, tgt.Code)
		}
	}

	srcID, tgtID := src.ID, tgt.ID
	storedSrcCode, storedTgtCode := src.Code, tgt.Code
	if kind == domain.RelationRelated && srcID > tgtID {
		srcID, tgtID = tgtID, srcID
		storedSrcCode, storedTgtCode = tgt.Code, src.Code
	}

	created, err := s.relations.AddRelation(ctx, domain.TaskRelation{
		SourceTaskID: srcID,
		TargetTaskID: tgtID,
		Kind:         kind,
		CreatedAt:    s.now().UTC(),
	})
	if err != nil {
		return TaskRelationItem{}, err
	}

	other := tgt
	direction := string(kind)
	isBlocking := kind == domain.RelationBlockedBy && isOpenStatus(other.Status)
	return TaskRelationItem{
		ID:          created.ID,
		SyncID:      created.SyncID,
		Kind:        kind,
		Direction:   direction,
		SourceCode:  storedSrcCode,
		TargetCode:  storedTgtCode,
		OtherTaskID: other.ID,
		OtherCode:   other.Code,
		OtherTitle:  other.Title,
		OtherStatus: string(other.Status),
		IsBlocking:  isBlocking,
		CreatedAt:   created.CreatedAt,
	}, nil
}

// Remove deletes a relation between sourceRef and targetRef.
func (s *RelationService) Remove(ctx context.Context, sourceRef string, kindRaw string, targetRef string) error {
	kind, err := domain.ParseRelationKind(kindRaw)
	if err != nil {
		return err
	}
	src, err := resolveTaskRef(ctx, s.tasks, sourceRef)
	if err != nil {
		return err
	}
	tgt, err := resolveTaskRef(ctx, s.tasks, targetRef)
	if err != nil {
		return err
	}
	srcID, tgtID := src.ID, tgt.ID
	if kind == domain.RelationRelated && srcID > tgtID {
		srcID, tgtID = tgtID, srcID
	}
	return s.relations.DeleteRelation(ctx, srcID, tgtID, kind)
}

// List returns all resolved relations involving taskRef.
func (s *RelationService) List(ctx context.Context, taskRef string) ([]TaskRelationItem, error) {
	task, err := resolveTaskRef(ctx, s.tasks, taskRef)
	if err != nil {
		return nil, err
	}
	return s.ListByTaskID(ctx, task.ID)
}

// ListByTaskID returns all resolved relations involving taskID.
func (s *RelationService) ListByTaskID(ctx context.Context, taskID int64) ([]TaskRelationItem, error) {
	rels, err := s.relations.ListRelationsForTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if len(rels) == 0 {
		return nil, nil
	}
	byID := make(map[int64]domain.Task, len(rels)+1)
	for _, r := range rels {
		for _, id := range []int64{r.SourceTaskID, r.TargetTaskID} {
			if _, ok := byID[id]; ok {
				continue
			}
			t, err := s.tasks.GetTaskByID(ctx, id)
			if err != nil {
				continue
			}
			byID[id] = t
		}
	}

	out := make([]TaskRelationItem, 0, len(rels))
	for _, r := range rels {
		src, okSrc := byID[r.SourceTaskID]
		tgt, okTgt := byID[r.TargetTaskID]
		if !okSrc || !okTgt {
			continue
		}
		var (
			direction  string
			other      domain.Task
			isBlocking bool
		)
		switch r.Kind {
		case domain.RelationBlockedBy:
			if r.SourceTaskID == taskID {
				direction = "blocked_by"
				other = tgt
				isBlocking = isOpenStatus(other.Status)
			} else {
				direction = "blocks"
				other = src
			}
		default:
			direction = "related"
			if r.SourceTaskID == taskID {
				other = tgt
			} else {
				other = src
			}
		}
		out = append(out, TaskRelationItem{
			ID:          r.ID,
			SyncID:      r.SyncID,
			Kind:        r.Kind,
			Direction:   direction,
			SourceCode:  src.Code,
			TargetCode:  tgt.Code,
			OtherTaskID: other.ID,
			OtherCode:   other.Code,
			OtherTitle:  other.Title,
			OtherStatus: string(other.Status),
			IsBlocking:  isBlocking,
			CreatedAt:   r.CreatedAt,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Direction != out[j].Direction {
			return relationOrderRank(out[i].Direction) < relationOrderRank(out[j].Direction)
		}
		return strings.ToLower(out[i].OtherCode) < strings.ToLower(out[j].OtherCode)
	})
	return out, nil
}

// SummaryByTask returns open/total relation counts indexed by task ID.
func (s *RelationService) SummaryByTask(ctx context.Context) (map[int64]TaskRelationSummary, error) {
	rels, err := s.relations.ListAllRelations(ctx)
	if err != nil {
		return nil, err
	}
	if len(rels) == 0 {
		return map[int64]TaskRelationSummary{}, nil
	}
	allTasks, err := s.tasks.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		return nil, err
	}
	statusByID := make(map[int64]domain.TaskStatus, len(allTasks))
	for _, t := range allTasks {
		statusByID[t.ID] = t.Status
	}

	out := make(map[int64]TaskRelationSummary)
	for _, r := range rels {
		switch r.Kind {
		case domain.RelationBlockedBy:
			srcSum := out[r.SourceTaskID]
			srcSum.TotalBlockedBy++
			if st, ok := statusByID[r.TargetTaskID]; ok && isOpenStatus(st) {
				srcSum.OpenBlockedBy++
			}
			out[r.SourceTaskID] = srcSum

			tgtSum := out[r.TargetTaskID]
			tgtSum.Blocks++
			out[r.TargetTaskID] = tgtSum
		case domain.RelationRelated:
			srcSum := out[r.SourceTaskID]
			srcSum.Related++
			out[r.SourceTaskID] = srcSum

			tgtSum := out[r.TargetTaskID]
			tgtSum.Related++
			out[r.TargetTaskID] = tgtSum
		}
	}
	return out, nil
}

func isOpenStatus(st domain.TaskStatus) bool {
	return st != domain.StatusDone && st != domain.StatusCanceled
}

func relationOrderRank(direction string) int {
	switch direction {
	case "blocked_by":
		return 0
	case "blocks":
		return 1
	default:
		return 2
	}
}

// createsBlockedByCycle returns true if adding edge (source blocked_by target)
// introduces a cycle in the directed blocked_by graph (source -> target).
func createsBlockedByCycle(existing []domain.TaskRelation, sourceID, targetID int64) bool {
	adj := make(map[int64][]int64)
	for _, r := range existing {
		if r.Kind == domain.RelationBlockedBy {
			adj[r.SourceTaskID] = append(adj[r.SourceTaskID], r.TargetTaskID)
		}
	}
	visited := map[int64]bool{}
	queue := []int64{targetID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == sourceID {
			return true
		}
		if visited[cur] {
			continue
		}
		visited[cur] = true
		queue = append(queue, adj[cur]...)
	}
	return false
}
