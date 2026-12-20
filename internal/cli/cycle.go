package cli

import (
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

func newCycleCmd(rt *appRuntime) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cycle",
		Short: "Manage sprints/cycles",
	}

	cmd.AddCommand(
		newCycleAddCmd(rt),
		newCycleListCmd(rt),
		newCycleActivateCmd(rt),
		newCycleCloseCmd(rt),
		newCycleUpdateCmd(rt),
		newCycleDeleteCmd(rt),
	)
	return cmd
}

func newCycleAddCmd(rt *appRuntime) *cobra.Command {
	var (
		startRaw string
		endRaw   string
		active   bool
	)

	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Create a new cycle",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var startDate, endDate time.Time
			var err error
			if strings.TrimSpace(startRaw) != "" {
				startDate, err = time.Parse(time.DateOnly, strings.TrimSpace(startRaw))
				if err != nil {
					return fmt.Errorf("%w: invalid --start date %q (expected YYYY-MM-DD)", domain.ErrInvalidInput, startRaw)
				}
			}
			if strings.TrimSpace(endRaw) != "" {
				endDate, err = time.Parse(time.DateOnly, strings.TrimSpace(endRaw))
				if err != nil {
					return fmt.Errorf("%w: invalid --end date %q (expected YYYY-MM-DD)", domain.ErrInvalidInput, endRaw)
				}
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycle, err := svcs.cycle.Create(cmd.Context(), service.CreateCycleInput{
				Name:      args[0],
				StartDate: startDate,
				EndDate:   endDate,
				Active:    active,
			})
			if err != nil {
				return err
			}

			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Created cycle %d: %s (%s..%s, %s)\n",
				cycle.ID,
				cycle.Name,
				cycle.StartDate.Format(time.DateOnly),
				cycle.EndDate.Format(time.DateOnly),
				cycle.Status,
			)
			return err
		},
	}

	cmd.Flags().StringVar(&startRaw, "start", "", "Start date (YYYY-MM-DD, defaults to today)")
	cmd.Flags().StringVar(&endRaw, "end", "", "End date (YYYY-MM-DD, defaults to start + 14 days)")
	cmd.Flags().BoolVar(&active, "active", false, "Create cycle directly as active")
	return cmd
}

func newCycleListCmd(rt *appRuntime) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all cycles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycles, err := svcs.cycle.List(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				type jsonCycle struct {
					ID        int64  `json:"id"`
					Name      string `json:"name"`
					Status    string `json:"status"`
					StartDate string `json:"start_date"`
					EndDate   string `json:"end_date"`
				}
				out := make([]jsonCycle, 0, len(cycles))
				for _, c := range cycles {
					out = append(out, jsonCycle{
						ID:        c.ID,
						Name:      c.Name,
						Status:    string(c.Status),
						StartDate: c.StartDate.Format(time.DateOnly),
						EndDate:   c.EndDate.Format(time.DateOnly),
					})
				}
				return writeJSON(cmd.OutOrStdout(), out)
			}
			if len(cycles) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "No cycles found.")
				return err
			}

			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 2, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tSTART\tEND")
			for _, c := range cycles {
				_, _ = fmt.Fprintf(
					tw,
					"%d\t%s\t%s\t%s\t%s\n",
					c.ID,
					c.Name,
					c.Status,
					c.StartDate.Format(time.DateOnly),
					c.EndDate.Format(time.DateOnly),
				)
			}
			return tw.Flush()
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output cycles as JSON")
	return cmd
}

func newCycleActivateCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "activate <id>",
		Short: "Mark a cycle as active",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parsePositiveID(args[0], "cycle id")
			if err != nil {
				return err
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycle, err := svcs.cycle.Activate(cmd.Context(), id)
			if err != nil {
				return err
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Activated cycle %d: %s\n", cycle.ID, cycle.Name)
			return err
		},
	}
}

func newCycleCloseCmd(rt *appRuntime) *cobra.Command {
	var nextID int64

	cmd := &cobra.Command{
		Use:   "close <id>",
		Short: "Close a cycle and optionally migrate pending tasks to another cycle",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parsePositiveID(args[0], "cycle id")
			if err != nil {
				return err
			}

			var nextPtr *int64
			if cmd.Flags().Changed("next") {
				if nextID <= 0 {
					return fmt.Errorf("%w: --next cycle id must be positive", domain.ErrInvalidInput)
				}
				n := nextID
				nextPtr = &n
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			outcome, err := svcs.cycle.Close(cmd.Context(), id, nextPtr)
			if err != nil {
				return err
			}

			if nextPtr != nil {
				_, err = fmt.Fprintf(
					cmd.OutOrStdout(),
					"Closed cycle %d: %s (migrated %d pending task(s) to cycle %d)\n",
					outcome.Cycle.ID,
					outcome.Cycle.Name,
					outcome.MigratedTasks,
					*nextPtr,
				)
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Closed cycle %d: %s\n", outcome.Cycle.ID, outcome.Cycle.Name)
			return err
		},
	}

	cmd.Flags().Int64Var(&nextID, "next", 0, "Target cycle ID for migrating backlog/todo/in_progress tasks")
	return cmd
}

func parsePositiveID(raw, label string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%w: invalid %s %q", domain.ErrInvalidInput, label, raw)
	}
	return id, nil
}

func newCycleUpdateCmd(rt *appRuntime) *cobra.Command {
	var (
		name     string
		startRaw string
		endRaw   string
	)

	cmd := &cobra.Command{
		Use:   "update <id>",
		Short: "Update a cycle's name or dates",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parsePositiveID(args[0], "cycle id")
			if err != nil {
				return err
			}

			flags := cmd.Flags()
			if !flags.Changed("name") && !flags.Changed("start") && !flags.Changed("end") {
				return fmt.Errorf("%w: specify at least one of --name, --start, or --end", domain.ErrInvalidInput)
			}

			var startDate, endDate time.Time
			if flags.Changed("start") {
				startDate, err = time.Parse(time.DateOnly, strings.TrimSpace(startRaw))
				if err != nil {
					return fmt.Errorf("%w: invalid --start date %q (expected YYYY-MM-DD)", domain.ErrInvalidInput, startRaw)
				}
			}
			if flags.Changed("end") {
				endDate, err = time.Parse(time.DateOnly, strings.TrimSpace(endRaw))
				if err != nil {
					return fmt.Errorf("%w: invalid --end date %q (expected YYYY-MM-DD)", domain.ErrInvalidInput, endRaw)
				}
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycle, err := svcs.cycle.Update(cmd.Context(), service.UpdateCycleInput{
				ID:        id,
				Name:      name,
				StartDate: startDate,
				EndDate:   endDate,
			})
			if err != nil {
				return err
			}

			_, err = fmt.Fprintf(
				cmd.OutOrStdout(),
				"Updated cycle %d: %s (%s..%s)\n",
				cycle.ID,
				cycle.Name,
				cycle.StartDate.Format(time.DateOnly),
				cycle.EndDate.Format(time.DateOnly),
			)
			return err
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "New cycle name")
	cmd.Flags().StringVar(&startRaw, "start", "", "New start date (YYYY-MM-DD)")
	cmd.Flags().StringVar(&endRaw, "end", "", "New end date (YYYY-MM-DD)")
	return cmd
}

func newCycleDeleteCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <id>",
		Short: "Delete a cycle (tasks in this cycle are unassigned)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parsePositiveID(args[0], "cycle id")
			if err != nil {
				return err
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			if err := svcs.cycle.Delete(cmd.Context(), id); err != nil {
				return err
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Deleted cycle %d\n", id)
			return err
		},
	}
}
