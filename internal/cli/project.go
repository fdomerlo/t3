package cli

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

func newProjectCmd(rt *appRuntime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "project",
		Short: "Manage projects",
	}

	cmd.AddCommand(
		newProjectAddCmd(rt),
		newProjectListCmd(rt),
		newProjectUpdateCmd(rt),
		newProjectDeleteCmd(rt),
	)
	return cmd
}

func newProjectAddCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "add <KEY> <name>",
		Short: "Create a new project (key: 2-8 uppercase alphanumeric characters)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			project, err := svcs.project.Create(cmd.Context(), args[0], args[1])
			if err != nil {
				return err
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created project %s: %s\n", project.Key, project.Name)
			return err
		},
	}
}

func newProjectListCmd(rt *appRuntime) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all projects",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			projects, err := svcs.project.List(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				type jsonProject struct {
					ID        int64  `json:"id"`
					Key       string `json:"key"`
					Name      string `json:"name"`
					CreatedAt string `json:"created_at"`
				}
				out := make([]jsonProject, 0, len(projects))
				for _, p := range projects {
					out = append(out, jsonProject{
						ID:        p.ID,
						Key:       p.Key,
						Name:      p.Name,
						CreatedAt: p.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
					})
				}
				return writeJSON(cmd.OutOrStdout(), out)
			}
			if len(projects) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "No projects found.")
				return err
			}

			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 2, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "KEY\tNAME\tCREATED")
			for _, p := range projects {
				_, _ = fmt.Fprintf(
					tw,
					"%s\t%s\t%s\n",
					p.Key,
					p.Name,
					p.CreatedAt.In(rt.loc()).Format("2006-01-02"),
				)
			}
			return tw.Flush()
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output projects as JSON")
	return cmd
}

func newProjectUpdateCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "update <KEY> <name>",
		Short: "Rename an existing project",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			project, err := svcs.project.Update(cmd.Context(), args[0], args[1])
			if err != nil {
				return err
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Updated project %s: %s\n", project.Key, project.Name)
			return err
		},
	}
}

func newProjectDeleteCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <KEY>",
		Short: "Delete an empty project (cannot delete INBOX or projects with tasks)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			if err := svcs.project.Delete(cmd.Context(), args[0]); err != nil {
				return err
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Deleted project %s\n", args[0])
			return err
		},
	}
}
