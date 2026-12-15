package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

type jsonChecklistItem struct {
	ID       int64  `json:"id"`
	TaskID   int64  `json:"task_id"`
	Title    string `json:"title"`
	Done     bool   `json:"done"`
	Position int    `json:"position"`
}

func newChecklistCmd(rt *appRuntime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "checklist",
		Short: "Manage task checklist items",
	}

	cmd.AddCommand(
		newChecklistAddCmd(rt),
		newChecklistListCmd(rt),
		newChecklistToggleCmd(rt),
		newChecklistSetDoneCmd(rt, "done", "Mark a checklist item as done", true),
		newChecklistSetDoneCmd(rt, "undone", "Mark a checklist item as not done", false),
		newChecklistDeleteCmd(rt),
	)

	return cmd
}

func newChecklistAddCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "add <task-code-or-id> <title...>",
		Short: "Add a checklist item to a task",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			title := strings.Join(args[1:], " ")
			item, err := svcs.checklist.Add(cmd.Context(), args[0], title)
			if err != nil {
				return err
			}
			task, _, err := svcs.checklist.List(cmd.Context(), args[0])
			if err != nil {
				_, printErr := fmt.Fprintf(cmd.OutOrStdout(), "Added #%d: %s\n", item.ID, item.Title)
				return printErr
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Added #%d to %s: %s\n", item.ID, task.Code, item.Title)
			return err
		},
	}
}

func newChecklistListCmd(rt *appRuntime) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list <task-code-or-id>",
		Short: "List checklist items for a task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			task, items, err := svcs.checklist.List(cmd.Context(), args[0])
			if err != nil {
				return err
			}

			if asJSON {
				out := make([]jsonChecklistItem, 0, len(items))
				for _, it := range items {
					out = append(out, jsonChecklistItem{
						ID:       it.ID,
						TaskID:   it.TaskID,
						Title:    it.Title,
						Done:     it.Done,
						Position: it.Position,
					})
				}
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				enc.SetEscapeHTML(false)
				return enc.Encode(out)
			}

			if len(items) == 0 {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "No checklist items for %s.\n", task.Code)
				return err
			}

			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s Checklist (%d/%d)\n", task.Code, task.Checklist.Done, task.Checklist.Total); err != nil {
				return err
			}
			for _, it := range items {
				mark := " "
				if it.Done {
					mark = "x"
				}
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  #%d [%s] %s\n", it.ID, mark, it.Title); err != nil {
					return err
				}
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output checklist items as JSON")
	return cmd
}

func newChecklistToggleCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "toggle <item-id>",
		Short: "Toggle a checklist item between done and not done",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parsePositiveID(strings.TrimPrefix(strings.TrimSpace(args[0]), "#"), "checklist item id")
			if err != nil {
				return err
			}
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			item, err := svcs.checklist.Toggle(cmd.Context(), id)
			if err != nil {
				return err
			}
			mark := " "
			if item.Done {
				mark = "x"
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "#%d [%s] %s\n", item.ID, mark, item.Title)
			return err
		},
	}
}

func newChecklistSetDoneCmd(rt *appRuntime, use, short string, done bool) *cobra.Command {
	return &cobra.Command{
		Use:   use + " <item-id>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parsePositiveID(strings.TrimPrefix(strings.TrimSpace(args[0]), "#"), "checklist item id")
			if err != nil {
				return err
			}
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			item, err := svcs.checklist.SetDone(cmd.Context(), id, done)
			if err != nil {
				return err
			}
			mark := " "
			if item.Done {
				mark = "x"
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "#%d [%s] %s\n", item.ID, mark, item.Title)
			return err
		},
	}
}

func newChecklistDeleteCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <item-id>",
		Short: "Delete a checklist item",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parsePositiveID(strings.TrimPrefix(strings.TrimSpace(args[0]), "#"), "checklist item id")
			if err != nil {
				return err
			}
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			if err := svcs.checklist.Delete(cmd.Context(), id); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Deleted checklist item #%d\n", id)
			return err
		},
	}
}
