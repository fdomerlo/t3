package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
	"github.com/fdomerlo/tui-task-traker/internal/sync/rclone"
)

func newSyncCmd(rt *appRuntime) *cobra.Command {
	var remoteFlag string

	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Synchronize SQLite snapshots with a remote storage via rclone",
	}

	cmd.PersistentFlags().StringVar(
		&remoteFlag,
		"remote",
		"",
		"Remote rclone target (overrides T3_RCLONE_REMOTE; default: gdrive:apps/t3/data.db)",
	)

	cmd.AddCommand(
		newSyncPushCmd(rt, &remoteFlag),
		newSyncPullCmd(rt, &remoteFlag),
	)
	return cmd
}

func newSyncPushCmd(rt *appRuntime, remoteFlag *string) *cobra.Command {
	return &cobra.Command{
		Use:   "push",
		Short: "Create a consistent snapshot and upload it to remote via rclone",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dbPath, err := sqlite.ResolveDBPath(rt.dbFlag)
			if err != nil {
				return err
			}
			return rclone.PushWithOutput(cmd.Context(), dbPath, *remoteFlag, cmd.OutOrStdout())
		},
	}
}

func newSyncPullCmd(rt *appRuntime, remoteFlag *string) *cobra.Command {
	return &cobra.Command{
		Use:   "pull",
		Short: "Download remote database via rclone, verify integrity, and restore atomically",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dbPath, err := sqlite.ResolveDBPath(rt.dbFlag)
			if err != nil {
				return err
			}

			// Do not hold any open Store connection on dbPath while pulling and restoring.
			resolvedRemote := rclone.ResolveRemote(*remoteFlag)
			backupPath, err := rclone.Pull(cmd.Context(), dbPath, *remoteFlag)
			if err != nil {
				return err
			}

			if backupPath != "" {
				_, err = fmt.Fprintf(
					cmd.OutOrStdout(),
					"Pulled %s -> %s (backup: %s)\n",
					resolvedRemote,
					dbPath,
					backupPath,
				)
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Pulled %s -> %s\n", resolvedRemote, dbPath)
			return err
		},
	}
}
