package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

// ChecklistService orchestrates embedded checklist items on parent tasks.
type ChecklistService struct {
	tasks      domain.TaskRepository
	checklists domain.ChecklistRepository
	now        Clock
}

type ChecklistOption func(*ChecklistService)

func WithChecklistClock(clock Clock) ChecklistOption {
	return func(s *ChecklistService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func NewChecklistService(
	tasks domain.TaskRepository,
	checklists domain.ChecklistRepository,
	opts ...ChecklistOption,
) *ChecklistService {
	svc := &ChecklistService{
		tasks:      tasks,
		checklists: checklists,
		now:        defaultClock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

func (s *ChecklistService) Add(ctx context.Context, taskRef, title string) (domain.ChecklistItem, error) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return domain.ChecklistItem{}, fmt.Errorf("%w: checklist item title is required", domain.ErrInvalidInput)
	}
	task, err := resolveTaskRef(ctx, s.tasks, taskRef)
	if err != nil {
		return domain.ChecklistItem{}, err
	}
	return s.checklists.AddChecklistItem(ctx, domain.ChecklistItem{
		TaskID:    task.ID,
		Title:     trimmed,
		Done:      false,
		CreatedAt: s.now().UTC(),
	})
}

func (s *ChecklistService) List(ctx context.Context, taskRef string) (domain.Task, []domain.ChecklistItem, error) {
	task, err := resolveTaskRef(ctx, s.tasks, taskRef)
	if err != nil {
		return domain.Task{}, nil, err
	}
	items, err := s.checklists.ListChecklistItems(ctx, task.ID)
	if err != nil {
		return domain.Task{}, nil, err
	}
	return task, items, nil
}

func (s *ChecklistService) Toggle(ctx context.Context, itemID int64) (domain.ChecklistItem, error) {
	return s.checklists.ToggleChecklistItem(ctx, itemID)
}

func (s *ChecklistService) SetDone(ctx context.Context, itemID int64, done bool) (domain.ChecklistItem, error) {
	existing, err := s.checklists.GetChecklistItemByID(ctx, itemID)
	if err != nil {
		return domain.ChecklistItem{}, err
	}
	return s.checklists.UpdateChecklistItem(ctx, itemID, existing.Title, done)
}

func (s *ChecklistService) Rename(ctx context.Context, itemID int64, title string) (domain.ChecklistItem, error) {
	existing, err := s.checklists.GetChecklistItemByID(ctx, itemID)
	if err != nil {
		return domain.ChecklistItem{}, err
	}
	return s.checklists.UpdateChecklistItem(ctx, itemID, title, existing.Done)
}

func (s *ChecklistService) Delete(ctx context.Context, itemID int64) error {
	return s.checklists.DeleteChecklistItem(ctx, itemID)
}
