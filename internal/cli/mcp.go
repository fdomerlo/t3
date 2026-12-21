package cli

import (
	"github.com/spf13/cobra"

	"github.com/fdomerlo/t3/internal/mcp"
)

func newMCPCmd(rt *appRuntime) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Start a Model Context Protocol (MCP) JSON-RPC 2.0 server over stdio",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			srv, err := mcp.NewServer(mcp.Dependencies{
				Projects:   svcs.project,
				Cycles:     svcs.cycle,
				Tasks:      svcs.task,
				Timers:     svcs.timer,
				Labels:     svcs.label,
				Checklists: svcs.checklist,
				Notes:      svcs.note,
				Agenda:     svcs.agenda,
				Goals:      svcs.goal,
				Budgets:    svcs.budget,
				Relations:  svcs.relation,
				Reports:    svcs.report,
				Reviews:    svcs.review,
				Sync:       svcs.sync,
				Version:    rt.version,
				Clock:      rt.clock,
				Location:   rt.location,
				In:         cmd.InOrStdin(),
				Out:        cmd.OutOrStdout(),
				Err:        cmd.ErrOrStderr(),
			})
			if err != nil {
				return err
			}
			return srv.Serve(cmd.Context())
		},
	}
}
