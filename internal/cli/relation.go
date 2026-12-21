package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

func newRelationCmd(rt *appRuntime) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "relation",
		Aliases: []string{"rel", "link"},
		Short:   "Manage task relations (blocked_by / related)",
	}
	cmd.AddCommand(
		newRelationAddCmd(rt),
		newRelationListCmd(rt),
		newRelationDeleteCmd(rt),
	)
	return cmd
}

func newRelationAddCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "add <source_code|id> <blocked_by|related> <target_code|id>",
		Short: "Link two tasks (source blocked_by target, or related)",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			item, err := svcs.relation.Add(cmd.Context(), args[0], args[1], args[2])
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Linked %s %s %s (%s)\n", item.SourceCode, item.Kind, item.TargetCode, item.OtherStatus)
			return err
		},
	}
}

func newRelationListCmd(rt *appRuntime) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list <code|id>",
		Short: "List relations for a task",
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
			items, err := svcs.relation.ListByTaskID(cmd.Context(), task.ID)
			if err != nil {
				return err
			}
			if asJSON {
				if items == nil {
					items = []service.TaskRelationItem{}
				}
				return writeJSON(cmd.OutOrStdout(), map[string]any{
					"task":      task.Code,
					"relations": items,
				})
			}
			if len(items) == 0 {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "No relations for %s.\n", task.Code)
				return err
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 2, 2, ' ', 0)
			for _, it := range items {
				tag := it.Direction
				if it.IsBlocking {
					tag += " [!]"
				}
				_, _ = fmt.Fprintf(tw, "%s\t%s\t[%s]\t%s\n", tag, it.OtherCode, it.OtherStatus, it.OtherTitle)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output relations as JSON")
	return cmd
}

func newRelationDeleteCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:     "delete <source_code|id> <blocked_by|related> <target_code|id>",
		Aliases: []string{"rm", "remove"},
		Short:   "Remove a relation between two tasks",
		Args:    cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			kind, err := domain.ParseRelationKind(args[1])
			if err != nil {
				return err
			}
			if err := svcs.relation.Remove(cmd.Context(), args[0], string(kind), args[2]); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Removed relation %s %s %s\n", strings.ToUpper(args[0]), kind, strings.ToUpper(args[2]))
			return err
		},
	}
}
