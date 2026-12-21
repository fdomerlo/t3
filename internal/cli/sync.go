package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/t3/internal/doctor"
	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
	"github.com/fdomerlo/t3/internal/sync/config"
	"github.com/fdomerlo/t3/internal/sync/rclone"
)

type syncFlags struct {
	backend string
	remote  string
	branch  string
	repoDir string
	asJSON  bool
}

func (f syncFlags) overrides() config.Overrides {
	return config.Overrides{
		Backend:  f.backend,
		Remote:   f.remote,
		Branch:   f.branch,
		LocalDir: f.repoDir,
	}
}

func newSyncCmd(rt *appRuntime) *cobra.Command {
	var flags syncFlags

	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Synchronize tasks and time entries across devices (Git or rclone)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			res, err := svcs.sync.Sync(cmd.Context(), service.SyncOptions{
				Overrides: flags.overrides(),
			})
			if err != nil {
				return err
			}
			sanitizeSyncResult(&res)
			if flags.asJSON {
				return writeSyncJSON(cmd.OutOrStdout(), res)
			}
			return writeSyncResultTable(cmd.OutOrStdout(), res)
		},
	}

	cmd.PersistentFlags().StringVar(&flags.backend, "backend", "", "Sync backend (git|rclone)")
	cmd.PersistentFlags().StringVar(&flags.remote, "remote", "", "Remote target (Git repo URL or rclone remote)")
	cmd.PersistentFlags().StringVar(&flags.branch, "branch", "", "Git branch name (default: main)")
	cmd.PersistentFlags().StringVar(&flags.repoDir, "repo-dir", "", "Local Git sync directory override")
	cmd.PersistentFlags().BoolVar(&flags.asJSON, "json", false, "Output sync result or status as JSON")

	cmd.AddCommand(
		newSyncInitCmd(rt, &flags),
		newSyncStatusCmd(rt, &flags),
		newSyncPushCmd(rt, &flags),
		newSyncPullCmd(rt, &flags),
	)
	return cmd
}

func newSyncInitCmd(rt *appRuntime, flags *syncFlags) *cobra.Command {
	var noViews bool

	cmd := &cobra.Command{
		Use:   "init <remote>",
		Short: "Initialize and connect multi-device sync repository",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			includeViews := !noViews
			res, err := svcs.sync.Init(cmd.Context(), service.InitSyncInput{
				Backend:      flags.backend,
				Remote:       args[0],
				Branch:       flags.branch,
				LocalDir:     flags.repoDir,
				IncludeViews: &includeViews,
			})
			if err != nil {
				return err
			}
			sanitizeSyncResult(&res)
			if flags.asJSON {
				return writeSyncJSON(cmd.OutOrStdout(), res)
			}
			return writeSyncResultTable(cmd.OutOrStdout(), res)
		},
	}

	cmd.Flags().BoolVar(&noViews, "no-views", false, "Do not sync TUI saved views (views.json)")
	return cmd
}

func newSyncStatusCmd(rt *appRuntime, flags *syncFlags) *cobra.Command {
	var fetch bool

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show sync configuration and local vs remote status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			st, err := svcs.sync.Status(cmd.Context(), flags.overrides(), fetch)
			if err != nil {
				return err
			}
			st.Remote = doctor.RedactURLCredentials(st.Remote)
			if flags.asJSON {
				return writeSyncJSON(cmd.OutOrStdout(), st)
			}
			return writeSyncStatusTable(cmd.OutOrStdout(), st)
		},
	}

	cmd.Flags().BoolVar(&fetch, "fetch", false, "Fetch remote state before computing ahead/behind counts")
	return cmd
}

func newSyncPushCmd(rt *appRuntime, flags *syncFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "push",
		Short: "Export changes and push to remote",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			resolved, err := config.Resolve(rt.syncConfigPath, flags.overrides())
			if err != nil {
				return err
			}

			if resolved.Backend == config.BackendRclone {
				dbPath, err := sqlite.ResolveDBPath(rt.dbFlag)
				if err != nil {
					return err
				}
				if !flags.asJSON {
					return rclone.PushWithOutput(cmd.Context(), dbPath, resolved.Remote, cmd.OutOrStdout())
				}
				var buf strings.Builder
				if err := rclone.PushWithOutput(cmd.Context(), dbPath, resolved.Remote, &buf); err != nil {
					return err
				}
				res := service.SyncResult{
					Action:  "push",
					Backend: resolved.Backend,
					Remote:  resolved.Remote,
					Pushed:  true,
					Message: strings.TrimSpace(buf.String()),
				}
				sanitizeSyncResult(&res)
				return writeSyncJSON(cmd.OutOrStdout(), res)
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			res, err := svcs.sync.Push(cmd.Context(), service.SyncOptions{
				Overrides: flags.overrides(),
			})
			if err != nil {
				return err
			}
			sanitizeSyncResult(&res)
			if flags.asJSON {
				return writeSyncJSON(cmd.OutOrStdout(), res)
			}
			return writeSyncResultTable(cmd.OutOrStdout(), res)
		},
	}
}

func newSyncPullCmd(rt *appRuntime, flags *syncFlags) *cobra.Command {
	var noAutoResolve bool

	cmd := &cobra.Command{
		Use:   "pull",
		Short: "Pull updates from remote and apply locally",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			resolved, err := config.Resolve(rt.syncConfigPath, flags.overrides())
			if err != nil {
				return err
			}

			if resolved.Backend == config.BackendRclone {
				dbPath, err := sqlite.ResolveDBPath(rt.dbFlag)
				if err != nil {
					return err
				}
				// Do not hold any open Store connection on dbPath while pulling and restoring.
				backupPath, err := rclone.Pull(cmd.Context(), dbPath, resolved.Remote)
				if err != nil {
					return err
				}
				if flags.asJSON {
					res := service.SyncResult{
						Action:     "pull",
						Backend:    resolved.Backend,
						Remote:     resolved.Remote,
						Pulled:     true,
						BackupPath: backupPath,
					}
					sanitizeSyncResult(&res)
					return writeSyncJSON(cmd.OutOrStdout(), res)
				}
				if backupPath != "" {
					_, err = fmt.Fprintf(
						cmd.OutOrStdout(),
						"Pulled %s -> %s (backup: %s)\n",
						doctor.RedactURLCredentials(resolved.Remote),
						dbPath,
						backupPath,
					)
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "Pulled %s -> %s\n", doctor.RedactURLCredentials(resolved.Remote), dbPath)
				return err
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			res, err := svcs.sync.Pull(cmd.Context(), service.SyncOptions{
				Overrides:     flags.overrides(),
				NoAutoResolve: noAutoResolve,
			})
			if err != nil {
				return err
			}
			sanitizeSyncResult(&res)
			if flags.asJSON {
				return writeSyncJSON(cmd.OutOrStdout(), res)
			}
			return writeSyncResultTable(cmd.OutOrStdout(), res)
		},
	}

	cmd.Flags().BoolVar(&noAutoResolve, "no-auto-resolve", false, "Abort rebase on conflicts instead of LWW auto-resolution")
	return cmd
}

func sanitizeSyncResult(res *service.SyncResult) {
	if res == nil {
		return
	}
	res.Remote = doctor.RedactURLCredentials(res.Remote)
	res.Message = doctor.RedactSecrets(res.Message)
}

func writeSyncJSON(w io.Writer, payload any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(payload)
}

func writeSyncStatusTable(w io.Writer, st service.SyncStatus) error {
	if _, err := fmt.Fprintf(
		w,
		"Sync: configured=%t  backend=%s  remote=%s\n",
		st.Configured,
		st.Backend,
		st.Remote,
	); err != nil {
		return err
	}
	if st.Backend == config.BackendGit {
		_, _ = fmt.Fprintf(
			w,
			"Git:  state=%s  branch=%s  ahead=%d  behind=%d  dirty=%t\n",
			st.Git.State,
			st.Git.Branch,
			st.Git.Ahead,
			st.Git.Behind,
			st.Git.Dirty,
		)
		if st.LocalDir != "" {
			_, _ = fmt.Fprintf(w, "Dir:  %s\n", st.LocalDir)
		}
		if st.DeviceID != "" {
			_, _ = fmt.Fprintf(w, "Dev:  %s\n", st.DeviceID)
		}
	}
	return nil
}

func writeSyncResultTable(w io.Writer, res service.SyncResult) error {
	var parts []string
	if res.Cloned {
		parts = append(parts, "cloned")
	}
	if res.Pulled {
		parts = append(parts, "pulled")
	}
	if res.Committed {
		parts = append(parts, "committed "+res.CommitSHA)
	}
	if res.Pushed {
		parts = append(parts, "pushed")
	}
	if len(parts) == 0 {
		parts = append(parts, "up-to-date")
	}

	if _, err := fmt.Fprintf(
		w,
		"Sync %s (%s -> %s): %s\n",
		res.Action,
		res.Backend,
		res.Remote,
		strings.Join(parts, ", "),
	); err != nil {
		return err
	}

	s := res.Summary
	if s.TasksCreated+s.TasksUpdated+s.TasksDeleted+s.TasksRenumbered+s.TimeEntriesCreated+s.TimeEntriesDeleted > 0 {
		_, _ = fmt.Fprintf(
			w,
			"Applied: +%d tasks, ~%d updated, -%d deleted, %d renumbered, +%d entries, -%d entries\n",
			s.TasksCreated,
			s.TasksUpdated,
			s.TasksDeleted,
			s.TasksRenumbered,
			s.TimeEntriesCreated,
			s.TimeEntriesDeleted,
		)
	}
	for _, c := range res.ResolvedConflicts {
		_, _ = fmt.Fprintf(w, "Resolved conflict (LWW): %s\n", c)
	}
	for _, warn := range res.Warnings {
		_, _ = fmt.Fprintf(w, "Warning: %s\n", warn)
	}
	return nil
}
