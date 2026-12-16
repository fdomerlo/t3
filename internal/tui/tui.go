package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/tui-task-traker/internal/service"
)

const (
	DefaultPomodoroDuration = 25 * time.Minute
	DefaultBreakDuration    = 5 * time.Minute
	// DefaultIdleThreshold is how long an active timer can run without user
	// interaction before the TUI asks whether the user is still working.
	DefaultIdleThreshold = 30 * time.Minute
)

type Notifier func(title, body string)
type BellFunc func()

type Config struct {
	TaskSvc          *service.TaskService
	TimerSvc         *service.TimerService
	ProjectSvc       *service.ProjectService
	CycleSvc         *service.CycleService
	ReportSvc        *service.ReportService
	ReviewSvc        *service.ReviewService
	AgendaSvc        *service.AgendaService
	GoalSvc          *service.GoalService
	LabelSvc         *service.LabelService
	ChecklistSvc     *service.ChecklistService
	TransferSvc      *service.TransferService
	SyncSvc          *service.SyncService
	PomodoroDuration time.Duration
	BreakDuration    time.Duration
	Clock            service.Clock
	Location         *time.Location
	Notifier         Notifier
	Bell             BellFunc
	ViewStore        ViewStore
	IdleThreshold    time.Duration
	Version          string
}

// Run launches the interactive Bubble Tea TUI.
func Run(ctx context.Context, cfg Config, out io.Writer) error {
	if out == nil {
		out = os.Stdout
	}
	if cfg.Bell == nil {
		cfg.Bell = func() {
			_, _ = fmt.Fprint(out, "\a")
		}
	}
	if cfg.Notifier == nil {
		cfg.Notifier = defaultDesktopNotify
	}

	m := NewModel(ctx, cfg)
	p := tea.NewProgram(
		m,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
		tea.WithContext(ctx),
		tea.WithOutput(out),
	)
	_, err := p.Run()
	return err
}

func defaultDesktopNotify(title, body string) {
	path, err := exec.LookPath("notify-send")
	if err != nil || path == "" {
		return
	}
	cmd := exec.Command(path, title, body)
	if err := cmd.Start(); err != nil {
		return
	}
	go func() {
		_ = cmd.Wait()
	}()
}
