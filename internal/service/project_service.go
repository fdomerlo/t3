package service

import (
	"context"
	"strings"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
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
