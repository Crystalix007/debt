// Package cli implements the Cobra command surface for the debt analyzer. All
// command logic lives here (inside internal/) so it is testable without
// spawning a binary.
package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"debt/internal/analyze"
	"debt/internal/model"
	"debt/internal/report"
)

// Execute runs the CLI with args and returns a process exit code. Errors are
// written to stderr with a nonzero exit code; JSON goes to stdout.
func Execute(args []string, stdout, stderr io.Writer) int {
	root := NewRootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.Execute(); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

// NewRootCmd builds the debt command tree.
func NewRootCmd() *cobra.Command {
	var configFile string
	root := &cobra.Command{
		Use:           "debt",
		Short:         "Deterministic, evidence-backed software-debt analyzer",
		Long:          "debt measures software debt as an eight-axis evidence vector with coverage, confidence and deterministic evidence. It never reports a single opaque fitness score; --composite is an optional human-only rollup.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(&configFile, "config", "", "path to .debt.toml (default: <PATH>/.debt.toml when present)")
	root.AddCommand(
		newScanCmd(&configFile),
		newExplainCmd(&configFile),
		newDiffCmd(&configFile),
		newTargetsCmd(&configFile),
		newReportCmd(&configFile),
		newConfigCmd(),
		newMetricsCmd(),
		newVersionCmd(),
	)
	return root
}

func checkFormat(format string, allowed ...string) error {
	for _, a := range allowed {
		if format == a {
			return nil
		}
	}
	return fmt.Errorf("unsupported format %q (allowed: %v)", format, allowed)
}

func writeBytes(cmd *cobra.Command, b []byte) error {
	_, err := cmd.OutOrStdout().Write(b)
	return err
}

func scanOptions(path, rev, configFile string, axes []string, composite, llm, fullHistory bool, historyWindow, top int) analyze.Options {
	return analyze.Options{
		Path:             path,
		Rev:              rev,
		ConfigFile:       configFile,
		Axes:             axes,
		IncludeComposite: composite,
		HistoryWindow:    historyWindow,
		FullHistory:      fullHistory,
		TopPerAxis:       top,
		LLM:              llm,
	}
}

func renderReport(format string, rep model.Report) ([]byte, error) {
	switch format {
	case "json":
		return report.JSON(rep)
	case "md":
		return []byte(report.Markdown(rep)), nil
	case "text":
		return []byte(report.Text(rep)), nil
	default:
		return nil, fmt.Errorf("unsupported format %q", format)
	}
}

func warnLLM(cmd *cobra.Command, rep model.Report) {
	if rep.LLM != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "warning: LLM layer is not implemented in this slice; deterministic scan only. The LLM layer will be optional, advisory, cited and cached in the next slice.")
	}
}

func defaultPath(args []string) string {
	if len(args) > 0 && args[0] != "" {
		return args[0]
	}
	return "."
}
