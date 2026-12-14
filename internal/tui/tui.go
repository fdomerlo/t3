package tui

import (
	"context"
	"io"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/tui-task-traker/internal/service"
)

// Run launches the interactive Bubble Tea TUI.
func Run(ctx context.Context, taskSvc *service.TaskService, timerSvc *service.TimerService, out io.Writer) error {
	if out == nil {
		out = os.Stdout
	}
	m := NewModel(ctx, taskSvc, timerSvc)
	p := tea.NewProgram(
		m,
		tea.WithAltScreen(),
		tea.WithContext(ctx),
		tea.WithOutput(out),
	)
	_, err := p.Run()
	return err
}
