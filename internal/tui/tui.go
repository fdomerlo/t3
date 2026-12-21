package tui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/doctor"
	"github.com/fdomerlo/t3/internal/service"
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

// SnapshotRestoreResult describes the outcome of a TUI-triggered local snapshot restore.
type SnapshotRestoreResult struct {
	BackupPath   string
	NeedsRestart bool
}

type Config struct {
	TaskSvc             *service.TaskService
	TimerSvc            *service.TimerService
	ProjectSvc          *service.ProjectService
	CycleSvc            *service.CycleService
	ReportSvc           *service.ReportService
	ReviewSvc           *service.ReviewService
	AgendaSvc           *service.AgendaService
	GoalSvc             *service.GoalService
	BudgetSvc           *service.BudgetService
	LabelSvc            *service.LabelService
	ChecklistSvc        *service.ChecklistService
	NoteSvc             *service.NoteService
	TransferSvc         *service.TransferService
	SyncSvc             *service.SyncService
	RelationSvc         *service.RelationService
	DoctorRunner        func(context.Context) doctor.Report
	SnapshotFunc        func(ctx context.Context, destPath string, overwrite bool) (int64, error)
	SnapshotVerifyFunc  func(ctx context.Context, srcPath string) error
	SnapshotRestoreFunc func(ctx context.Context, srcPath string) (SnapshotRestoreResult, error)
	DataVersion         func(context.Context) (int64, error)
	PomodoroDuration time.Duration
	BreakDuration    time.Duration
	Clock            service.Clock
	Location         *time.Location
	Notifier         Notifier
	Bell             BellFunc
	ViewStore        ViewStore
	IdleThreshold    time.Duration
	Version          string
	Commit           string
	StartupNotice    string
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

	programOut := out
	if f, ok := terminalFile(out); ok {
		programOut = newSyncTTYWriter(f)
	}

	m := NewModel(ctx, cfg)
	p := tea.NewProgram(
		m,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
		tea.WithFPS(120),
		tea.WithContext(ctx),
		tea.WithOutput(programOut),
	)
	_, err := p.Run()
	return err
}

var (
	syncUpdateBegin = []byte("\x1b[?2026h")
	syncUpdateEnd   = []byte("\x1b[?2026l")
)

// syncOutputWriter wraps each frame Write from Bubble Tea in DEC Mode 2026
// synchronized update sequences so GPU-composited terminals (e.g. Wayland/Hyprland)
// paint each frame atomically without tearing or partial-line flicker.
type syncOutputWriter struct {
	mu  sync.Mutex
	dst io.Writer
	buf bytes.Buffer
}

func newSyncOutputWriter(dst io.Writer) *syncOutputWriter {
	return &syncOutputWriter{dst: dst}
}

func (w *syncOutputWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf.Reset()
	w.buf.Grow(len(syncUpdateBegin) + len(p) + len(syncUpdateEnd))
	w.buf.Write(syncUpdateBegin)
	w.buf.Write(p)
	w.buf.Write(syncUpdateEnd)
	if _, err := w.dst.Write(w.buf.Bytes()); err != nil {
		return 0, err
	}
	return len(p), nil
}

// syncTTYWriter embeds *os.File so Bubble Tea still recognizes it as a term.File
// (io.ReadWriteCloser + Fd() uintptr) for SIGWINCH / term.GetSize window resizes,
// while routing all frame writes through DEC Mode 2026 synchronized output.
type syncTTYWriter struct {
	*os.File
	sw *syncOutputWriter
}

func newSyncTTYWriter(f *os.File) *syncTTYWriter {
	return &syncTTYWriter{
		File: f,
		sw:   newSyncOutputWriter(f),
	}
}

func (w *syncTTYWriter) Write(p []byte) (int, error) {
	return w.sw.Write(p)
}

func terminalFile(w io.Writer) (*os.File, bool) {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return nil, false
	}
	info, err := f.Stat()
	if err != nil {
		return nil, false
	}
	if (info.Mode() & os.ModeCharDevice) == 0 {
		return nil, false
	}
	return f, true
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
