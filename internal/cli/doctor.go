package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/t3/internal/doctor"
)

var errDoctorFailed = errors.New("doctor checks failed")

func newDoctorCmd(rt *appRuntime) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose database integrity, migrations, sync config, and optional dependencies",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			rep := doctor.Run(cmd.Context(), doctor.Options{
				DBFlag:           rt.dbFlag,
				SyncConfigPath:   rt.syncConfigPath,
				CalDAVConfigPath: rt.caldavConfigPath,
				Version:          rt.version,
				Commit:           rt.commit,
			})
			var err error
			if asJSON {
				err = writeJSON(cmd.OutOrStdout(), rep)
			} else {
				err = writeDoctorTable(cmd.OutOrStdout(), rep)
			}
			if err != nil {
				return err
			}
			if rep.FailedCount > 0 {
				return fmt.Errorf("%w: %d check(s) failed", errDoctorFailed, rep.FailedCount)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output diagnostic report as JSON")
	return cmd
}

func writeDoctorTable(w io.Writer, rep doctor.Report) error {
	if _, err := fmt.Fprintf(w, "t3 doctor — status: %s (fail=%d, warn=%d)\nDB: %s\n\n", strings.ToUpper(string(rep.Status)), rep.FailedCount, rep.WarnCount, rep.DBPath); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	for _, c := range rep.Checks {
		badge := fmt.Sprintf("[%s]", strings.ToUpper(string(c.Status)))
		line := c.Message
		if c.Detail != "" {
			line += " (" + c.Detail + ")"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", badge, c.Name, line)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if rep.FailedCount > 0 {
		_, err := fmt.Fprintln(w, "\nRecovery guide: restore from a snapshot, .pre-migration.*.bak, or .pre-sync.*.bak file (see README 'Backup, Restore & Recovery' and docs/ARCHITECTURE.md 'Sync Guarantees, Limits & Recovery Runbook').")
		return err
	}
	return nil
}
