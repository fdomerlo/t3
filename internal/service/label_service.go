package service

import (
	"context"
	"fmt"

	"github.com/fdomerlo/t3/internal/domain"
)

type LabelService struct {
	labels domain.LabelRepository
}

func NewLabelService(labels domain.LabelRepository) *LabelService {
	return &LabelService{labels: labels}
}

func (s *LabelService) List(ctx context.Context) ([]domain.Label, error) {
	if s == nil || s.labels == nil {
		return nil, fmt.Errorf("label repository not configured")
	}
	return s.labels.ListLabels(ctx)
}

func (s *LabelService) Create(ctx context.Context, name string) (domain.Label, error) {
	if s == nil || s.labels == nil {
		return domain.Label{}, fmt.Errorf("label repository not configured")
	}
	label := domain.Label{Name: domain.NormalizeLabel(name)}
	if err := label.Validate(); err != nil {
		return domain.Label{}, err
	}
	return s.labels.GetOrCreateLabel(ctx, label.Name)
}

func (s *LabelService) Delete(ctx context.Context, name string) error {
	if s == nil || s.labels == nil {
		return fmt.Errorf("label repository not configured")
	}
	return s.labels.DeleteLabel(ctx, name)
}
