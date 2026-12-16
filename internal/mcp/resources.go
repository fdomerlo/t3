package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

const activeContextResourceURI = "t3://context/active"

type resourceDefinition struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type resourcesListResult struct {
	Resources []resourceDefinition `json:"resources"`
}

type resourceReadParams struct {
	URI string `json:"uri"`
}

type resourceContentsItem struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text"`
}

type resourceReadResult struct {
	Contents []resourceContentsItem `json:"contents"`
}

func (s *Server) handleResourcesList() resourcesListResult {
	return resourcesListResult{
		Resources: []resourceDefinition{
			{
				URI:         activeContextResourceURI,
				Name:        "Active Work Context",
				Description: "Lightweight JSON snapshot of the active cycle, running timer, in-progress tasks, focus progress, and recent handoff notes.",
				MimeType:    "application/json",
			},
		},
	}
}

func (s *Server) handleResourcesRead(ctx context.Context, uri string) (resourceReadResult, error) {
	if strings.TrimSpace(uri) != activeContextResourceURI {
		return resourceReadResult{}, fmt.Errorf("unknown resource URI %q", uri)
	}

	payload, err := s.buildActiveContextPayload(ctx)
	if err != nil {
		return resourceReadResult{}, err
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return resourceReadResult{}, fmt.Errorf("encode active context resource: %w", err)
	}

	return resourceReadResult{
		Contents: []resourceContentsItem{
			{
				URI:      activeContextResourceURI,
				MimeType: "application/json",
				Text:     string(encoded),
			},
		},
	}, nil
}

func (s *Server) buildActiveContextPayload(ctx context.Context) (map[string]any, error) {
	var activeCycle *cycleItem
	cycle, err := s.cycles.GetActive(ctx)
	if err == nil {
		item := toCycleItem(cycle)
		activeCycle = &item
	} else if !errors.Is(err, domain.ErrCycleNotFound) {
		return nil, err
	}

	timerStatus, err := s.timers.Status(ctx)
	if err != nil {
		return nil, err
	}
	timerPayload := map[string]any{
		"active": timerStatus.Active,
	}
	if timerStatus.Active {
		timerPayload["task_code"] = timerStatus.Task.Code
		timerPayload["task_title"] = timerStatus.Task.Title
		timerPayload["started_at"] = timerStatus.Entry.StartedAt.UTC().Format(time.RFC3339)
		timerPayload["elapsed_seconds"] = int64(timerStatus.Elapsed / time.Second)
	}

	inProgressStatus := domain.StatusInProgress
	inProgressTasks, err := s.tasks.ListTasks(ctx, domain.TaskFilter{Status: &inProgressStatus})
	if err != nil {
		return nil, err
	}
	inProgressItems, err := s.tasksToItems(ctx, inProgressTasks)
	if err != nil {
		return nil, err
	}

	var focusProgress *service.FocusProgress
	if s.goals != nil {
		prog, err := s.goals.Progress(ctx, s.location)
		if err != nil {
			return nil, err
		}
		focusProgress = &prog
	}

	type handoffItem struct {
		TaskCode  string `json:"task_code"`
		Author    string `json:"author"`
		Body      string `json:"body"`
		CreatedAt string `json:"created_at"`
		ts        time.Time
	}
	recentHandoffs := make([]handoffItem, 0)
	if s.notes != nil {
		allTasks, err := s.tasks.ListTasks(ctx, domain.TaskFilter{})
		if err != nil {
			return nil, err
		}
		sort.Slice(allTasks, func(i, j int) bool {
			return allTasks[i].UpdatedAt.After(allTasks[j].UpdatedAt)
		})
		scanLimit := min(len(allTasks), 20)
		for _, t := range allTasks[:scanLimit] {
			_, notes, err := s.notes.List(ctx, t.Code)
			if err != nil {
				return nil, err
			}
			for _, n := range notes {
				if n.Kind == domain.NoteKindHandoff {
					recentHandoffs = append(recentHandoffs, handoffItem{
						TaskCode:  t.Code,
						Author:    n.Author,
						Body:      n.Body,
						CreatedAt: n.CreatedAt.UTC().Format(time.RFC3339),
						ts:        n.CreatedAt,
					})
				}
			}
		}
		sort.Slice(recentHandoffs, func(i, j int) bool {
			return recentHandoffs[i].ts.After(recentHandoffs[j].ts)
		})
		if len(recentHandoffs) > 5 {
			recentHandoffs = recentHandoffs[:5]
		}
	}

	return map[string]any{
		"generated_at":      s.now().UTC().Format(time.RFC3339),
		"active_cycle":      activeCycle,
		"active_timer":      timerPayload,
		"in_progress_tasks": inProgressItems,
		"focus_progress":    focusProgress,
		"recent_handoffs":   recentHandoffs,
	}, nil
}
