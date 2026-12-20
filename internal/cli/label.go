package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func newLabelCmd(rt *appRuntime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "label",
		Short: "Manage reusable task labels",
	}
	cmd.AddCommand(
		newLabelAddCmd(rt),
		newLabelListCmd(rt),
		newLabelDeleteCmd(rt),
	)
	return cmd
}

func newLabelAddCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "add <name>",
		Short: "Create a label (idempotent)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			label, err := svcs.label.Create(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Label %s ready\n", label.Name)
			return err
		},
	}
}

func newLabelListCmd(rt *appRuntime) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List labels",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			labels, err := svcs.label.List(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				type jsonLabel struct {
					ID   int64  `json:"id"`
					Name string `json:"name"`
				}
				out := make([]jsonLabel, 0, len(labels))
				for _, l := range labels {
					out = append(out, jsonLabel{ID: l.ID, Name: l.Name})
				}
				return writeJSON(cmd.OutOrStdout(), out)
			}
			if len(labels) == 0 {
				_, err = fmt.Fprintln(cmd.OutOrStdout(), "No labels found.")
				return err
			}
			for _, label := range labels {
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), label.Name); err != nil {
					return err
				}
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output labels as JSON")
	return cmd
}

func newLabelDeleteCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a label and detach it from tasks",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			if err := svcs.label.Delete(cmd.Context(), args[0]); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Label %s deleted\n", strings.ToLower(strings.TrimSpace(args[0])))
			return err
		},
	}
}
