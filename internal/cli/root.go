package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/t3/internal/calendar"
	"github.com/fdomerlo/t3/internal/doctor"
	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
	"github.com/fdomerlo/t3/internal/sync/git"
	"github.com/fdomerlo/t3/internal/sync/rclone"
	"github.com/fdomerlo/t3/internal/tui"
	"github.com/fdomerlo/t3/internal/version"
)

type TUIRunner func(ctx context.Context, cfg tui.Config, out io.Writer) error

type Options struct {
	Clock            service.Clock
	Location         *time.Location
	TUIRunner        TUIRunner
	Version          *version.Info
	SyncConfigPath   string
	SyncViewsPath    string
	SyncGitClient    *git.Client
	CalDAVConfigPath string
}

type appRuntime struct {
	dbFlag           string
	pomodoroDur      time.Duration
	breakDur         time.Duration
	clock            service.Clock
	location         *time.Location
	tuiRunner        TUIRunner
	version          string
	commit           string
	syncConfigPath   string
	syncViewsPath    string
	syncGitClient    *git.Client
	caldavConfigPath string
	errOut           io.Writer
}

func (r *appRuntime) loc() *time.Location {
	if r != nil && r.location != nil {
		return r.location
	}
	return time.Local
}

type rcloneServiceAdapter struct{}

func (rcloneServiceAdapter) Push(ctx context.Context, dbPath, remote string) (string, error) {
	var buf strings.Builder
	if err := rclone.PushWithOutput(ctx, dbPath, remote, &buf); err != nil {
		return "", err
	}
	return strings.TrimSpace(buf.String()), nil
}

func (rcloneServiceAdapter) Pull(ctx context.Context, dbPath, remote string) (string, error) {
	return rclone.Pull(ctx, dbPath, remote)
}

type caldavAgendaAdapter struct {
	client *calendar.Client
	err    error
}

func (a caldavAgendaAdapter) ListCalendarEvents(ctx context.Context, from, to time.Time) ([]service.CalendarEvent, error) {
	if a.err != nil {
		return nil, a.err
	}
	evs, err := a.client.Events(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]service.CalendarEvent, 0, len(evs))
	for _, ev := range evs {
		out = append(out, service.CalendarEvent{
			UID:        ev.UID,
			Summary:    ev.Summary,
			Location:   ev.Location,
			StartLocal: ev.Start,
			EndLocal:   ev.End,
			AllDay:     ev.AllDay,
		})
	}
	return out, nil
}

type runtimeServices struct {
	task                *service.TaskService
	timer               *service.TimerService
	project             *service.ProjectService
	cycle               *service.CycleService
	report              *service.ReportService
	review              *service.ReviewService
	agenda              *service.AgendaService
	goal                *service.GoalService
	budget              *service.BudgetService
	transfer            *service.TransferService
	label               *service.LabelService
	checklist           *service.ChecklistService
	note                *service.NoteService
	relation            *service.RelationService
	sync                *service.SyncService
	syncBackup          service.SyncBackupFunc
	snapshotFn          func(ctx context.Context, destPath string, overwrite bool) (int64, error)
	migrationBackupPath string
	dataVersion         func(context.Context) (int64, error)
}

func makeSyncBackupFunc(store *sqlite.Store) service.SyncBackupFunc {
	return func(ctx context.Context, dbPath string) (string, error) {
		if dbPath == "" || dbPath == ":memory:" {
			return "", nil
		}
		backupPath := fmt.Sprintf("%s.pre-sync.%s.bak", dbPath, time.Now().UTC().Format("20060102-150405"))
		if err := store.CreateSnapshotWithOptions(ctx, backupPath, sqlite.SnapshotOptions{Overwrite: true}); err != nil {
			return "", err
		}
		return backupPath, nil
	}
}

func (r *appRuntime) openServices(ctx context.Context) (runtimeServices, func() error, error) {
	return r.openServicesWithNotice(ctx, true)
}

func (r *appRuntime) openServicesWithNotice(ctx context.Context, emitNotice bool) (runtimeServices, func() error, error) {
	dbPath, err := sqlite.ResolveDBPath(r.dbFlag)
	if err != nil {
		return runtimeServices{}, nil, err
	}

	var migrationBackupPath string
	store, err := sqlite.OpenWithOptions(ctx, dbPath, sqlite.OpenOptions{
		OnPreMigrationBackup: func(backupPath string, _ []string) {
			migrationBackupPath = backupPath
		},
	})
	if err != nil {
		return runtimeServices{}, nil, err
	}
	if migrationBackupPath == "" {
		migrationBackupPath = store.LastMigrationBackupPath()
	}
	if emitNotice && migrationBackupPath != "" && r.errOut != nil {
		_, _ = fmt.Fprintf(r.errOut, "Notice: pre-migration backup created at %s\n", migrationBackupPath)
	}

	taskSvc := service.NewTaskService(
		store, store, store,
		service.WithTaskClock(r.clock),
		service.WithCycleRepository(store),
		service.WithLabelRepository(store),
		service.WithTaskChecklistRepository(store),
		service.WithTaskLocation(r.location),
	)
	reportSvc := service.NewReportService(store, service.WithReportClock(r.clock), service.WithReportLocation(r.location))
	reviewSvc := service.NewReviewService(
		reportSvc,
		store,
		store,
		store,
		service.WithReviewClock(r.clock),
		service.WithReviewLocation(r.location),
		service.WithReviewTaskService(taskSvc),
	)
	agendaOpts := []service.AgendaOption{
		service.WithAgendaClock(r.clock),
		service.WithAgendaLocation(r.location),
	}
	if calClient, _, calErr := calendar.NewClientFromConfigFile(r.caldavConfigPath); calErr == nil {
		agendaOpts = append(agendaOpts, service.WithAgendaCalendarProvider(caldavAgendaAdapter{client: calClient}))
	} else if !errors.Is(calErr, calendar.ErrNotConfigured) {
		agendaOpts = append(agendaOpts, service.WithAgendaCalendarProvider(caldavAgendaAdapter{err: calErr}))
	}
	agendaSvc := service.NewAgendaService(
		store,
		store,
		store,
		store,
		agendaOpts...,
	)
	goalSvc := service.NewGoalService(
		store,
		reportSvc,
		service.WithGoalClock(r.clock),
		service.WithGoalLocation(r.location),
	)
	budgetSvc := service.NewBudgetService(
		store,
		store,
		store,
		store,
		store,
		service.WithBudgetClock(r.clock),
		service.WithBudgetLocation(r.location),
	)

	snapStore := service.NewSyncSnapshotStore(
		store, store, store, store, store, store, r.clock,
		service.WithSyncSnapshotChecklists(store),
		service.WithSyncSnapshotNotes(store),
		service.WithSyncSnapshotGoals(store),
		service.WithSyncSnapshotBudgets(store),
		service.WithSyncSnapshotRelations(store),
	)
	syncOpts := []service.SyncOption{
		service.WithSyncDBPath(dbPath),
		service.WithSyncClock(r.clock),
		service.WithSyncBackupFunc(makeSyncBackupFunc(store)),
		service.WithSyncRcloneBackend(rcloneServiceAdapter{}),
	}
	if r.syncConfigPath != "" {
		syncOpts = append(syncOpts, service.WithSyncConfigPath(r.syncConfigPath))
	}
	if r.syncViewsPath != "" {
		syncOpts = append(syncOpts, service.WithSyncViewsPath(r.syncViewsPath))
	}
	if r.syncGitClient != nil {
		syncOpts = append(syncOpts, service.WithSyncGitClient(r.syncGitClient))
	}

	svcs := runtimeServices{
		task:                taskSvc,
		timer:               service.NewTimerService(store, store, service.WithTimerClock(r.clock)),
		project:             service.NewProjectService(store, service.WithProjectClock(r.clock)),
		cycle:               service.NewCycleService(store, store, service.WithCycleClock(r.clock), service.WithCycleLocation(r.location)),
		report:              reportSvc,
		review:              reviewSvc,
		agenda:              agendaSvc,
		goal:                goalSvc,
		budget:              budgetSvc,
		transfer:            service.NewTransferService(store, store, store, store, service.WithTransferClock(r.clock), service.WithTransferLabelRepository(store), service.WithTransferChecklistRepository(store), service.WithTransferNoteRepository(store), service.WithTransferBudgetRepository(store), service.WithTransferRelationRepository(store)),
		label:               service.NewLabelService(store),
		checklist:           service.NewChecklistService(store, store, service.WithChecklistClock(r.clock)),
		note:                service.NewNoteService(store, store, service.WithNoteClock(r.clock)),
		relation:            service.NewRelationService(store, store, service.WithRelationClock(r.clock)),
		sync:                service.NewSyncService(snapStore, syncOpts...),
		syncBackup:          makeSyncBackupFunc(store),
		migrationBackupPath: migrationBackupPath,
		snapshotFn: func(snapCtx context.Context, destPath string, overwrite bool) (int64, error) {
			if err := store.CreateSnapshotWithOptions(snapCtx, destPath, sqlite.SnapshotOptions{
				Overwrite: overwrite,
			}); err != nil {
				return 0, err
			}
			if err := sqlite.VerifyDatabaseIntegrity(snapCtx, destPath); err != nil {
				return 0, fmt.Errorf("snapshot integrity check failed: %w", err)
			}
			info, err := os.Stat(destPath)
			if err != nil {
				return 0, nil
			}
			return info.Size(), nil
		},
		dataVersion: store.DataVersion,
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
		pomodoroDur:      tui.DefaultPomodoroDuration,
		breakDur:         tui.DefaultBreakDuration,
		clock:            opts.Clock,
		location:         opts.Location,
		tuiRunner:        runner,
		version:          verInfo.Version,
		commit:           verInfo.Commit,
		syncConfigPath:   opts.SyncConfigPath,
		syncViewsPath:    opts.SyncViewsPath,
		syncGitClient:    opts.SyncGitClient,
		caldavConfigPath: opts.CalDAVConfigPath,
	}

	rootCmd := &cobra.Command{
		Use:           "t3",
		Short:         "t3 — Time & Task Tracker (CLI/TUI/MCP)",
		Version:       verInfo.Short(),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			rt.errOut = cmd.ErrOrStderr()
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if rt.pomodoroDur <= 0 {
				return fmt.Errorf("%w: --pomodoro must be positive", domain.ErrInvalidInput)
			}
			if rt.breakDur <= 0 {
				return fmt.Errorf("%w: --break must be positive", domain.ErrInvalidInput)
			}

			var startupNotice string
			for {
				svcs, closeFn, err := rt.openServicesWithNotice(cmd.Context(), false)
				if err != nil {
					return err
				}

				tuiSyncOpts := []service.SyncOption{
					service.WithSyncInProcessDB(true),
					service.WithSyncClock(rt.clock),
					service.WithSyncBackupFunc(svcs.syncBackup),
				}
				if rt.syncConfigPath != "" {
					tuiSyncOpts = append(tuiSyncOpts, service.WithSyncConfigPath(rt.syncConfigPath))
				}
				if rt.syncViewsPath != "" {
					tuiSyncOpts = append(tuiSyncOpts, service.WithSyncViewsPath(rt.syncViewsPath))
				}
				if rt.syncGitClient != nil {
					tuiSyncOpts = append(tuiSyncOpts, service.WithSyncGitClient(rt.syncGitClient))
				}
				resolvedDBPath, _ := sqlite.ResolveDBPath(rt.dbFlag)
				if resolvedDBPath != "" {
					tuiSyncOpts = append(tuiSyncOpts, service.WithSyncDBPath(resolvedDBPath))
				}

				if startupNotice == "" && svcs.migrationBackupPath != "" {
					startupNotice = "Backup pre-migración creado: " + svcs.migrationBackupPath
				}

				var pendingRestore string
				cfg := tui.Config{
					TaskSvc:            svcs.task,
					TimerSvc:           svcs.timer,
					ProjectSvc:         svcs.project,
					CycleSvc:           svcs.cycle,
					ReportSvc:          svcs.report,
					ReviewSvc:          svcs.review,
					AgendaSvc:          svcs.agenda,
					GoalSvc:            svcs.goal,
					BudgetSvc:          svcs.budget,
					LabelSvc:           svcs.label,
					ChecklistSvc:       svcs.checklist,
					NoteSvc:            svcs.note,
					TransferSvc:        svcs.transfer,
					SyncSvc:            service.NewSyncService(svcs.sync.Snapshot(), tuiSyncOpts...),
					RelationSvc:        svcs.relation,
					SnapshotFunc:       svcs.snapshotFn,
					SnapshotVerifyFunc: sqlite.VerifyDatabaseIntegrity,
					SnapshotRestoreFunc: func(rCtx context.Context, srcPath string) (tui.SnapshotRestoreResult, error) {
						if err := sqlite.VerifyDatabaseIntegrity(rCtx, srcPath); err != nil {
							return tui.SnapshotRestoreResult{}, err
						}
						pendingRestore = srcPath
						return tui.SnapshotRestoreResult{NeedsRestart: true}, nil
					},
					DoctorRunner: func(diagCtx context.Context) doctor.Report {
						return doctor.Run(diagCtx, doctor.Options{
							DBFlag:           rt.dbFlag,
							DBPath:           resolvedDBPath,
							SyncConfigPath:   rt.syncConfigPath,
							CalDAVConfigPath: rt.caldavConfigPath,
							Version:          verInfo.Version,
							Commit:           verInfo.Commit,
						})
					},
					DataVersion:      svcs.dataVersion,
					PomodoroDuration: rt.pomodoroDur,
					BreakDuration:    rt.breakDur,
					Clock:            rt.clock,
					Location:         rt.location,
					Version:          verInfo.Version,
					Commit:           verInfo.Commit,
					StartupNotice:    startupNotice,
				}
				startupNotice = ""
				runErr := rt.tuiRunner(cmd.Context(), cfg, cmd.OutOrStdout())
				_ = closeFn()
				if runErr != nil || pendingRestore == "" {
					return runErr
				}
				backupPath, restoreErr := sqlite.RestoreSnapshot(cmd.Context(), pendingRestore, resolvedDBPath)
				if restoreErr != nil {
					startupNotice = "Error restaurando snapshot: " + restoreErr.Error()
				} else if backupPath != "" {
					startupNotice = fmt.Sprintf("Snapshot restaurado desde %s (backup: %s)", pendingRestore, backupPath)
				} else {
					startupNotice = "Snapshot restaurado desde " + pendingRestore
				}
			}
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
		newNoteCmd(rt),
		newLogCmd(rt),
		newReportCmd(rt),
		newReviewCmd(rt),
		newAgendaCmd(rt),
		newGoalCmd(rt),
		newBudgetCmd(rt),
		newExportCmd(rt),
		newImportCmd(rt),
		newSnapshotCmd(rt),
		newRelationCmd(rt),
		newSyncCmd(rt),
		newDoctorCmd(rt),
		newMCPCmd(rt),
		newVersionCmd(verInfo),
	)

	return rootCmd
}
