package cli

import (
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/t3/internal/domain"
)

func newLogCmd(rt *appRuntime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "log",
		Short: "Manage manual time entries",
	}

	cmd.AddCommand(
		newLogAddCmd(rt),
		newLogListCmd(rt),
		newLogEditCmd(rt),
		newLogDeleteCmd(rt),
	)
	return cmd
}

func newLogListCmd(rt *appRuntime) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list <code|id>",
		Short: "List time entries for a task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			task, err := svcs.task.GetTask(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			entries, err := svcs.timer.ListTimeEntries(cmd.Context(), task.Code)
			if err != nil {
				return err
			}
			now := time.Now().UTC()
			if rt.clock != nil {
				now = rt.clock().UTC()
			}
			if asJSON {
				type jsonTimeEntry struct {
					ID              int64   `json:"id"`
					TaskCode        string  `json:"task_code"`
					StartedAt       string  `json:"started_at"`
					EndedAt         *string `json:"ended_at,omitempty"`
					DurationSeconds int64   `json:"duration_seconds"`
					DurationHMS     string  `json:"duration_hms"`
					Note            string  `json:"note,omitempty"`
				}
				out := make([]jsonTimeEntry, 0, len(entries))
				for _, e := range entries {
					var endedPtr *string
					if e.EndedAt != nil {
						s := e.EndedAt.UTC().Format(time.RFC3339)
						endedPtr = &s
					}
					dur := e.Duration(now)
					out = append(out, jsonTimeEntry{
						ID:              e.ID,
						TaskCode:        task.Code,
						StartedAt:       e.StartedAt.UTC().Format(time.RFC3339),
						EndedAt:         endedPtr,
						DurationSeconds: int64(dur / time.Second),
						DurationHMS:     FormatDurationHMS(dur),
						Note:            e.Note,
					})
				}
				return writeJSON(cmd.OutOrStdout(), out)
			}
			if len(entries) == 0 {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "No time entries logged for %s.\n", task.Code)
				return err
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 2, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "ID\tSTARTED\tDURATION\tNOTE")
			for _, e := range entries {
				dur := e.Duration(now)
				_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", e.ID, e.StartedAt.In(rt.loc()).Format("2006-01-02 15:04"), FormatDurationHMS(dur), e.Note)
			}
			return tw.Flush()
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output time entries as JSON")
	return cmd
}

func newLogAddCmd(rt *appRuntime) *cobra.Command {
	var (
		durationRaw string
		note        string
	)

	cmd := &cobra.Command{
		Use:   "add <code|id>",
		Short: "Add a manual past time entry for a task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(durationRaw) == "" {
				return fmt.Errorf("%w: --duration is required (e.g. 45m, 1h30m)", domain.ErrInvalidInput)
			}
			dur, err := time.ParseDuration(strings.TrimSpace(durationRaw))
			if err != nil || dur <= 0 {
				return fmt.Errorf("%w: invalid --duration %q (use positive duration like 45m or 1h30m)", domain.ErrInvalidInput, durationRaw)
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			task, err := svcs.task.GetTask(cmd.Context(), args[0])
			if err != nil {
				return err
			}

			entry, err := svcs.timer.CreateManualTimeEntry(cmd.Context(), task.Code, dur, note)
			if err != nil {
				return err
			}

			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Logged %s [%s] (entry #%d)\n",
				task.Code,
				FormatDurationHMS(entry.Duration(time.Time{})),
				entry.ID,
			)
			return err
		},
	}

	cmd.Flags().StringVar(&durationRaw, "duration", "", "Duration to log (e.g. 45m, 1h30m)")
	cmd.Flags().StringVarP(&note, "note", "n", "", "Optional note for the time entry")
	return cmd
}

func newLogEditCmd(rt *appRuntime) *cobra.Command {
	var (
		durationRaw string
		note        string
	)

	cmd := &cobra.Command{
		Use:   "edit <entry-id>",
		Short: "Edit duration and note of an existing completed time entry",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entryID, err := strconv.ParseInt(strings.TrimSpace(args[0]), 10, 64)
			if err != nil || entryID <= 0 {
				return fmt.Errorf("%w: invalid entry id %q", domain.ErrInvalidInput, args[0])
			}
			if strings.TrimSpace(durationRaw) == "" {
				return fmt.Errorf("%w: --duration is required (e.g. 45m, 1h30m)", domain.ErrInvalidInput)
			}
			dur, err := time.ParseDuration(strings.TrimSpace(durationRaw))
			if err != nil || dur <= 0 {
				return fmt.Errorf("%w: invalid --duration %q (use positive duration like 45m or 1h30m)", domain.ErrInvalidInput, durationRaw)
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			updated, err := svcs.timer.UpdateTimeEntry(cmd.Context(), entryID, dur, note)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Updated entry #%d [%s]\n",
				updated.ID,
				FormatDurationHMS(updated.Duration(time.Time{})),
			)
			return err
		},
	}

	cmd.Flags().StringVar(&durationRaw, "duration", "", "New duration (e.g. 45m, 1h30m)")
	cmd.Flags().StringVarP(&note, "note", "n", "", "Updated note for the time entry")
	return cmd
}

func newLogDeleteCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:     "delete <entry-id>",
		Aliases: []string{"rm", "remove"},
		Short:   "Delete a time entry by ID",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			entryID, err := strconv.ParseInt(strings.TrimSpace(args[0]), 10, 64)
			if err != nil || entryID <= 0 {
				return fmt.Errorf("%w: invalid entry id %q", domain.ErrInvalidInput, args[0])
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			if err := svcs.timer.DeleteTimeEntry(cmd.Context(), entryID); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Deleted entry #%d\n", entryID)
			return err
		},
	}
}
