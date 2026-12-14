package cli

import (
	"context"
	"io"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
	"github.com/fdomerlo/tui-task-traker/internal/tui"
)

type TUIRunner func(ctx context.Context, taskSvc *service.TaskService, timerSvc *service.TimerService, out io.Writer) error

type Options struct {
	Clock     service.Clock
	TUIRunner TUIRunner
}

type appRuntime struct {
	dbFlag    string
	clock     service.Clock
	tuiRunner TUIRunner
}

func (r *appRuntime) openServices(ctx context.Context) (*service.TaskService, *service.TimerService, func() error, error) {
	dbPath, err := sqlite.ResolveDBPath(r.dbFlag)
	if err != nil {
		return nil, nil, nil, err
	}

	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		return nil, nil, nil, err
	}

	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(r.clock))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(r.clock))
	return taskSvc, timerSvc, store.Close, nil
}

func NewRootCmd(opts Options) *cobra.Command {
	runner := opts.TUIRunner
	if runner == nil {
		runner = tui.Run
	}

	rt := &appRuntime{
		clock:     opts.Clock,
		tuiRunner: runner,
	}

	rootCmd := &cobra.Command{
		Use:           "t3",
		Short:         "CLI/TUI task tracker and time tracker",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			taskSvc, timerSvc, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			return rt.tuiRunner(cmd.Context(), taskSvc, timerSvc, cmd.OutOrStdout())
		},
	}

	rootCmd.PersistentFlags().StringVar(
		&rt.dbFlag,
		"db",
		"",
		"Path to SQLite database file (overrides T3_DB_PATH and XDG default)",
	)

	rootCmd.AddCommand(
		newAddCmd(rt),
		newListCmd(rt),
		newStartCmd(rt),
		newStopCmd(rt),
		newStatusCmd(rt),
		newDoneCmd(rt),
	)

	return rootCmd
}
