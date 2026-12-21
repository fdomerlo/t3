package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/fdomerlo/t3/internal/domain"
)

type ProjectService struct {
	projects domain.ProjectRepository
	now      Clock
}

type ProjectOption func(*ProjectService)

func WithProjectClock(clock Clock) ProjectOption {
	return func(s *ProjectService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func NewProjectService(projects domain.ProjectRepository, opts ...ProjectOption) *ProjectService {
	svc := &ProjectService{
		projects: projects,
		now:      defaultClock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

func (s *ProjectService) Create(ctx context.Context, key, name string) (domain.Project, error) {
	project := domain.Project{
		Key:       domain.NormalizeProjectKey(key),
		Name:      strings.TrimSpace(name),
		CreatedAt: s.now().UTC(),
	}
	if err := project.Validate(); err != nil {
		return domain.Project{}, err
	}
	return s.projects.CreateProject(ctx, project)
}

func (s *ProjectService) List(ctx context.Context) ([]domain.Project, error) {
	return s.projects.ListProjects(ctx)
}

func (s *ProjectService) GetByKey(ctx context.Context, key string) (domain.Project, error) {
	return s.projects.GetProjectByKey(ctx, key)
}

func (s *ProjectService) GetByID(ctx context.Context, id int64) (domain.Project, error) {
	return s.projects.GetProjectByID(ctx, id)
}

func (s *ProjectService) Update(ctx context.Context, keyOrID string, name string) (domain.Project, error) {
	project, err := s.resolveProjectRef(ctx, keyOrID)
	if err != nil {
		return domain.Project{}, err
	}
	project.Name = strings.TrimSpace(name)
	if project.Name == "" {
		return domain.Project{}, fmt.Errorf("%w: project name is required", domain.ErrInvalidInput)
	}
	return s.projects.UpdateProject(ctx, project)
}

func (s *ProjectService) Delete(ctx context.Context, keyOrID string) error {
	project, err := s.resolveProjectRef(ctx, keyOrID)
	if err != nil {
		return err
	}
	return s.projects.DeleteProject(ctx, project.ID)
}

func (s *ProjectService) resolveProjectRef(ctx context.Context, ref string) (domain.Project, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return domain.Project{}, fmt.Errorf("%w: project key is required", domain.ErrInvalidInput)
	}
	if id, err := strconv.ParseInt(trimmed, 10, 64); err == nil && id > 0 {
		return s.projects.GetProjectByID(ctx, id)
	}
	key := domain.NormalizeProjectKey(trimmed)
	if key == "" {
		return domain.Project{}, fmt.Errorf("%w: project key is required", domain.ErrInvalidInput)
	}
	return s.projects.GetProjectByKey(ctx, key)
}
