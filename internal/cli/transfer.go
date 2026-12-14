package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

func newExportCmd(rt *appRuntime) *cobra.Command {
	var (
		formatRaw  string
		outputPath string
		projectKey string
		cycleRaw   string
		statusRaw  string
	)

	cmd := &cobra.Command{
		Use:   "export",
		Short: "Export projects, cycles, tasks, and time entries to JSON or Markdown",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := resolveExportFormat(formatRaw, outputPath)
			if err != nil {
				return err
			}

			var statusPtr *domain.TaskStatus
			if strings.TrimSpace(statusRaw) != "" {
				parsed, err := domain.ParseTaskStatus(statusRaw)
				if err != nil {
					return err
				}
				statusPtr = &parsed
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			cycleID, onlyNoCycle, err := parseCycleTarget(cmd.Context(), svcs, cycleRaw)
			if err != nil {
				return err
			}

			_, payload, err := svcs.transfer.Export(cmd.Context(), service.ExportInput{
				Format:      format,
				ProjectKey:  projectKey,
				Status:      statusPtr,
				CycleID:     cycleID,
				OnlyNoCycle: onlyNoCycle,
			})
			if err != nil {
				return err
			}

			outPath := strings.TrimSpace(outputPath)
			if outPath == "" || outPath == "-" {
				_, err = cmd.OutOrStdout().Write(payload)
				return err
			}

			if parent := filepath.Dir(outPath); parent != "" && parent != "." {
				if err := os.MkdirAll(parent, 0o755); err != nil {
					return fmt.Errorf("create export output dir %q: %w", parent, err)
				}
			}
			if err := os.WriteFile(outPath, payload, 0o644); err != nil {
				return fmt.Errorf("write export file %q: %w", outPath, err)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Exported (%s) to %s (%d bytes)\n", format, outPath, len(payload))
			return err
		},
	}

	cmd.Flags().StringVarP(&formatRaw, "format", "f", "", "Export format (json|md; auto-detected from --output, defaults to json)")
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Destination file path (defaults to stdout)")
	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Filter by project key")
	cmd.Flags().StringVar(&cycleRaw, "cycle", "", "Filter by cycle (active|<id>|none)")
	cmd.Flags().StringVarP(&statusRaw, "status", "s", "", "Filter by task status (backlog|todo|in_progress|done|canceled)")

	return cmd
}

func newImportCmd(rt *appRuntime) *cobra.Command {
	var (
		formatRaw  string
		projectKey string
		onConflict string
		asJSON     bool
	)

	cmd := &cobra.Command{
		Use:   "import <file|->",
		Short: "Import projects, cycles, tasks, and time entries from JSON or Markdown",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			src := strings.TrimSpace(args[0])
			var data []byte
			var err error
			if src == "-" {
				data, err = io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return fmt.Errorf("read stdin: %w", err)
				}
			} else {
				data, err = os.ReadFile(src)
				if err != nil {
					return fmt.Errorf("read import file %q: %w", src, err)
				}
			}

			format, err := resolveImportFormat(formatRaw, src, data)
			if err != nil {
				return err
			}
			strategy, err := service.ParseConflictStrategy(onConflict)
			if err != nil {
				return err
			}

			svcs, closeFn, err := rt.openServices(cmd.Context())
			if err != nil {
				return err
			}
			defer func() { _ = closeFn() }()

			outcome, err := svcs.transfer.Import(cmd.Context(), service.ImportInput{
				Format:            format,
				Data:              data,
				DefaultProjectKey: projectKey,
				OnConflict:        strategy,
			})
			if err != nil {
				return err
			}

			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(outcome)
			}

			if _, err := fmt.Fprintf(
				cmd.OutOrStdout(),
				"Imported (%s): projects=+%d, cycles=+%d, tasks=+%d (updated=%d, skipped=%d), entries=+%d (skipped=%d)\n",
				outcome.Format,
				outcome.ProjectsCreated,
				outcome.CyclesCreated,
				outcome.TasksCreated,
				outcome.TasksUpdated,
				outcome.TasksSkipped,
				outcome.TimeEntriesCreated,
				outcome.TimeEntriesSkipped,
			); err != nil {
				return err
			}
			for _, w := range outcome.Warnings {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Warning: %s\n", w); err != nil {
					return err
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&formatRaw, "format", "f", "", "Input format (json|md; auto-detected from filename or content)")
	cmd.Flags().StringVarP(&projectKey, "project", "p", "", "Default project key for Markdown items without a Project header")
	cmd.Flags().StringVar(&onConflict, "on-conflict", "skip", "Strategy when task code exists (skip|update|new)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output import result as JSON")

	return cmd
}

func resolveExportFormat(formatRaw, outputPath string) (service.TransferFormat, error) {
	if strings.TrimSpace(formatRaw) != "" {
		return service.ParseTransferFormat(formatRaw)
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(outputPath)))
	switch ext {
	case ".md", ".markdown":
		return service.FormatMarkdown, nil
	case ".json", "":
		return service.FormatJSON, nil
	default:
		return service.FormatJSON, nil
	}
}

func resolveImportFormat(formatRaw, src string, data []byte) (service.TransferFormat, error) {
	if strings.TrimSpace(formatRaw) != "" {
		return service.ParseTransferFormat(formatRaw)
	}
	if src != "-" {
		ext := strings.ToLower(filepath.Ext(src))
		switch ext {
		case ".md", ".markdown":
			return service.FormatMarkdown, nil
		case ".json":
			return service.FormatJSON, nil
		}
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		return service.FormatJSON, nil
	}
	return service.FormatMarkdown, nil
}
