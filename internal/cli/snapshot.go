package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
)

func newSnapshotCmd(rt *appRuntime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "snapshot",
		Short: "Create and restore consistent SQLite snapshots",
	}

	cmd.AddCommand(
		newSnapshotCreateCmd(rt),
		newSnapshotRestoreCmd(rt),
	)
	return cmd
}

func newSnapshotCreateCmd(rt *appRuntime) *cobra.Command {
	var overwrite bool

	cmd := &cobra.Command{
		Use:   "create <dest_path>",
		Short: "Create a compact, consistent SQLite snapshot using VACUUM INTO",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dbPath, err := sqlite.ResolveDBPath(rt.dbFlag)
			if err != nil {
				return err
			}

			store, err := sqlite.Open(cmd.Context(), dbPath)
			if err != nil {
				return err
			}
			defer func() { _ = store.Close() }()

			destPath := args[0]
			if err := store.CreateSnapshotWithOptions(cmd.Context(), destPath, sqlite.SnapshotOptions{
				Overwrite: overwrite,
			}); err != nil {
				return err
			}
			if err := store.Close(); err != nil {
				return err
			}

			info, err := os.Stat(destPath)
			if err != nil {
				_, pErr := fmt.Fprintf(cmd.OutOrStdout(), "Created snapshot %s\n", destPath)
				return pErr
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created snapshot %s (%d bytes)\n", destPath, info.Size())
			return err
		},
	}

	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "Overwrite destination file if it already exists")
	return cmd
}

func newSnapshotRestoreCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "restore <src_path>",
		Short: "Verify integrity and atomically restore a SQLite snapshot",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			targetDBPath, err := sqlite.ResolveDBPath(rt.dbFlag)
			if err != nil {
				return err
			}

			// Do not hold any open Store connection on targetDBPath while restoring.
			srcPath := args[0]
			backupPath, err := sqlite.RestoreSnapshot(cmd.Context(), srcPath, targetDBPath)
			if err != nil {
				return err
			}

			if backupPath != "" {
				_, err = fmt.Fprintf(
					cmd.OutOrStdout(),
					"Restored snapshot %s -> %s (backup: %s)\n",
					srcPath,
					targetDBPath,
					backupPath,
				)
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Restored snapshot %s -> %s\n", srcPath, targetDBPath)
			return err
		},
	}
}
