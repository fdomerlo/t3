package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

type jsonTaskNote struct {
	ID        int64           `json:"id"`
	SyncID    string          `json:"sync_id"`
	TaskID    int64           `json:"task_id"`
	Kind      domain.NoteKind `json:"kind"`
	Author    string          `json:"author"`
	Body      string          `json:"body"`
	CreatedAt string          `json:"created_at"`
}

func newNoteCmd(rt *appRuntime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "note",
		Short: "Manage structured work log notes on tasks",
	}

	cmd.AddCommand(
		newNoteAddCmd(rt),
		newNoteListCmd(rt),
		newNoteDeleteCmd(rt),
	)

	return cmd
}

func newNoteAddCmd(rt *appRuntime) *cobra.Command {
	var (
		kindRaw string
		author  string
	)

	cmd := &cobra.Command{
		Use:   "add <task-code-or-id> <body...>",
		Short: "Append a structured note (note|decision|blocker|handoff) to a task",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			body := strings.Join(args[1:], " ")
			note, err := svcs.note.Add(cmd.Context(), args[0], domain.NoteKind(kindRaw), author, body)
			if err != nil {
				return err
			}
			task, _, err := svcs.note.List(cmd.Context(), args[0])
			if err != nil {
				_, printErr := fmt.Fprintf(cmd.OutOrStdout(), "Added note #%d [%s] (%s): %s\n", note.ID, note.Kind, note.Author, note.Body)
				return printErr
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Added note #%d [%s] to %s (%s): %s\n", note.ID, note.Kind, task.Code, note.Author, note.Body)
			return err
		},
	}

	cmd.Flags().StringVarP(&kindRaw, "kind", "k", string(domain.NoteKindNote), "Note kind (note|decision|blocker|handoff)")
	cmd.Flags().StringVarP(&author, "author", "a", domain.DefaultNoteAuthor, "Author identifier (e.g. human, antigravity, opencode)")
	return cmd
}

func newNoteListCmd(rt *appRuntime) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list <task-code-or-id>",
		Short: "List work log notes for a task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			task, notes, err := svcs.note.List(cmd.Context(), args[0])
			if err != nil {
				return err
			}

			if asJSON {
				out := make([]jsonTaskNote, 0, len(notes))
				for _, n := range notes {
					out = append(out, jsonTaskNote{
						ID:        n.ID,
						SyncID:    n.SyncID,
						TaskID:    n.TaskID,
						Kind:      n.Kind,
						Author:    n.Author,
						Body:      n.Body,
						CreatedAt: n.CreatedAt.UTC().Format(time.RFC3339),
					})
				}
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				enc.SetEscapeHTML(false)
				return enc.Encode(out)
			}

			if len(notes) == 0 {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "No notes for %s.\n", task.Code)
				return err
			}

			loc := rt.location
			if loc == nil {
				loc = time.Local
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s Notes (%d)\n", task.Code, len(notes)); err != nil {
				return err
			}
			for _, n := range notes {
				ts := n.CreatedAt.In(loc).Format("2006-01-02 15:04")
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  #%d [%s] %s (%s): %s\n", n.ID, n.Kind, ts, n.Author, n.Body); err != nil {
					return err
				}
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output notes as JSON")
	return cmd
}

func newNoteDeleteCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <note-id>",
		Short: "Delete a task note",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parsePositiveID(strings.TrimPrefix(strings.TrimSpace(args[0]), "#"), "note id")
			if err != nil {
				return err
			}
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			if err := svcs.note.Delete(cmd.Context(), id); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Deleted note #%d\n", id)
			return err
		},
	}
}
