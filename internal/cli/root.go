package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
	"github.com/fdomerlo/tui-task-traker/internal/tui"
	"github.com/fdomerlo/tui-task-traker/internal/version"
)

type TUIRunner func(ctx context.Context, cfg tui.Config, out io.Writer) error

type Options struct {
	Clock     service.Clock
	Location  *time.Location
	TUIRunner TUIRunner
	Version   *version.Info
}

type appRuntime struct {
	dbFlag      string
	pomodoroDur time.Duration
	breakDur    time.Duration
	clock       service.Clock
	location    *time.Location
	tuiRunner   TUIRunner
	version     string
}

type runtimeServices struct {
	task     *service.TaskService
	timer    *service.TimerService
	project  *service.ProjectService
	cycle    *service.CycleService
	report   *service.ReportService
	review    *service.ReviewService
	agenda    *service.AgendaService
	goal      *service.GoalService
	transfer  *service.TransferService
	label     *service.LabelService
	checklist *service.ChecklistService
}

func (r *appRuntime) openServices(ctx context.Context) (runtimeServices, func() error, error) {
	dbPath, err := sqlite.ResolveDBPath(r.dbFlag)
	if err != nil {
		return runtimeServices{}, nil, err
	}

	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		return runtimeServices{}, nil, err
	}

	reportSvc := service.NewReportService(store, service.WithReportClock(r.clock), service.WithReportLocation(r.location))
	reviewSvc := service.NewReviewService(
		reportSvc,
		store,
		store,
		store,
		service.WithReviewClock(r.clock),
		service.WithReviewLocation(r.location),
	)
	agendaSvc := service.NewAgendaService(
		store,
		store,
		store,
		store,
		service.WithAgendaClock(r.clock),
		service.WithAgendaLocation(r.location),
	)
	goalSvc := service.NewGoalService(
		store,
		reportSvc,
		service.WithGoalClock(r.clock),
		service.WithGoalLocation(r.location),
	)

	svcs := runtimeServices{
		task: service.NewTaskService(
			store, store, store,
			service.WithTaskClock(r.clock),
			service.WithCycleRepository(store),
			service.WithLabelRepository(store),
			service.WithTaskChecklistRepository(store),
			service.WithTaskLocation(r.location),
		),
		timer:    service.NewTimerService(store, store, service.WithTimerClock(r.clock)),
		project:  service.NewProjectService(store, service.WithProjectClock(r.clock)),
		cycle:    service.NewCycleService(store, store, service.WithCycleClock(r.clock)),
		report:   reportSvc,
		review:   reviewSvc,
		agenda:   agendaSvc,
		goal:     goalSvc,
		transfer:  service.NewTransferService(store, store, store, store, service.WithTransferClock(r.clock), service.WithTransferLabelRepository(store), service.WithTransferChecklistRepository(store)),
		label:     service.NewLabelService(store),
		checklist: service.NewChecklistService(store, store, service.WithChecklistClock(r.clock)),
	}
	return svcs, store.Close, nil
}

func NewRootCmd(opts Options) *cobra.Command {
	runner := opts.TUIRunner
	if runner == nil {
		runner = tui.Run
	}

	verInfo := version.Current()
	if opts.Version != nil {
		verInfo = *opts.Version
	}

	rt := &appRuntime{
		pomodoroDur: tui.DefaultPomodoroDuration,
		breakDur:    tui.DefaultBreakDuration,
		clock:       opts.Clock,
		location:    opts.Location,
		tuiRunner:   runner,
		version:     verInfo.Version,
	}

	rootCmd := &cobra.Command{
		Use:           "t3",
		Short:         "CLI/TUI task tracker and time tracker",
		Version:       verInfo.Short(),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if rt.pomodoroDur <= 0 {
				return fmt.Errorf("%w: --pomodoro must be positive", domain.ErrInvalidInput)
			}
			if rt.breakDur <= 0 {
				return fmt.Errorf("%w: --break must be positive", domain.ErrInvalidInput)
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cfg := tui.Config{
				TaskSvc:          svcs.task,
				TimerSvc:         svcs.timer,
				ProjectSvc:       svcs.project,
				CycleSvc:         svcs.cycle,
				ReportSvc:        svcs.report,
				ReviewSvc:        svcs.review,
				AgendaSvc:        svcs.agenda,
				GoalSvc:          svcs.goal,
				LabelSvc:         svcs.label,
				ChecklistSvc:     svcs.checklist,
				TransferSvc:      svcs.transfer,
				PomodoroDuration: rt.pomodoroDur,
				BreakDuration:    rt.breakDur,
				Clock:            rt.clock,
				Location:         rt.location,
				Version:          verInfo.Version,
			}
			return rt.tuiRunner(cmd.Context(), cfg, cmd.OutOrStdout())
		},
	}

	rootCmd.SetVersionTemplate("{{.Name}} {{.Version}}\n")

	rootCmd.PersistentFlags().StringVar(
		&rt.dbFlag,
		"db",
		"",
		"Path to SQLite database file (overrides T3_DB_PATH and XDG default)",
	)
	rootCmd.Flags().DurationVar(
		&rt.pomodoroDur,
		"pomodoro",
		tui.DefaultPomodoroDuration,
		"Pomodoro focus block duration",
	)
	rootCmd.Flags().DurationVar(
		&rt.breakDur,
		"break",
		tui.DefaultBreakDuration,
		"Pomodoro break duration",
	)

	rootCmd.AddCommand(
		newAddCmd(rt),
		newListCmd(rt),
		newMoveCmd(rt),
		newEditCmd(rt),
		newDeleteCmd(rt),
		newStartCmd(rt),
		newResumeCmd(rt),
		newStopCmd(rt),
		newStatusCmd(rt),
		newDoneCmd(rt),
		newProjectCmd(rt),
		newCycleCmd(rt),
		newLabelCmd(rt),
		newChecklistCmd(rt),
		newLogCmd(rt),
		newReportCmd(rt),
		newReviewCmd(rt),
		newAgendaCmd(rt),
		newGoalCmd(rt),
		newExportCmd(rt),
		newImportCmd(rt),
		newSnapshotCmd(rt),
		newSyncCmd(rt),
		newMCPCmd(rt),
		newVersionCmd(verInfo),
	)

	return rootCmd
}
