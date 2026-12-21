package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

func (s *Server) handleRelation(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	if s.relations == nil {
		return nil, fmt.Errorf("%w: relation service not configured", domain.ErrInvalidInput)
	}
	var args struct {
		Action     string `json:"action"`
		Code       string `json:"code"`
		Kind       string `json:"kind"`
		TargetCode string `json:"target_code"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "list"
	}
	code := strings.TrimSpace(args.Code)
	if code == "" {
		return nil, fmt.Errorf("%w: code is required", domain.ErrInvalidInput)
	}

	switch action {
	case "list":
		task, err := s.tasks.GetTask(ctx, code)
		if err != nil {
			return nil, err
		}
		items, err := s.relations.ListByTaskID(ctx, task.ID)
		if err != nil {
			return nil, err
		}
		if items == nil {
			items = []service.TaskRelationItem{}
		}
		return map[string]any{
			"code":      task.Code,
			"relations": items,
		}, nil

	case "add":
		if strings.TrimSpace(args.Kind) == "" || strings.TrimSpace(args.TargetCode) == "" {
			return nil, fmt.Errorf("%w: kind and target_code are required for action='add'", domain.ErrInvalidInput)
		}
		item, err := s.relations.Add(ctx, code, args.Kind, args.TargetCode)
		if err != nil {
			return nil, err
		}
		return item, nil

	case "delete":
		if strings.TrimSpace(args.Kind) == "" || strings.TrimSpace(args.TargetCode) == "" {
			return nil, fmt.Errorf("%w: kind and target_code are required for action='delete'", domain.ErrInvalidInput)
		}
		if err := s.relations.Remove(ctx, code, args.Kind, args.TargetCode); err != nil {
			return nil, err
		}
		return map[string]any{
			"deleted":     true,
			"code":        strings.ToUpper(code),
			"kind":        strings.ToLower(strings.TrimSpace(args.Kind)),
			"target_code": strings.ToUpper(strings.TrimSpace(args.TargetCode)),
		}, nil

	default:
		return nil, fmt.Errorf("%w: invalid relation action %q (use list, add, or delete)", domain.ErrInvalidInput, args.Action)
	}
}
