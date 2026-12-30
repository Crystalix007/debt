package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Crystalix007/debt/internal/analyze"
	"github.com/Crystalix007/debt/internal/report"
)

func newBriefCmd(configFile *string) *cobra.Command {
	var (
		rev    string
		format string
		axes   []string
		top    int
	)
	cmd := &cobra.Command{
		Use:   "brief [PATH]",
		Short: "Emit a compact agent-facing debt summary (bounded axes + top targets)",
		Long: "Emit a bounded, deterministic summary of the same snapshot as scan: repo metadata, " +
			"eight-axis coverage-aware state, and the global top targets with short evidence. " +
			"Intended for agent prompts; full units/observations stay in scan/report JSON.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "text", "json"); err != nil {
				return err
			}
			if top <= 0 {
				return fmt.Errorf("--top must be positive")
			}
			if top > report.MaxBriefTop {
				return fmt.Errorf("--top must be at most %d", report.MaxBriefTop)
			}
			res, err := analyze.Run(scanOptions(defaultPath(args), rev, *configFile, axes, false, false, false, 0, top))
			if err != nil {
				return err
			}
			doc := report.BuildBriefDocument(*res.Report, top)
			if format == "json" {
				out, err := report.JSONBrief(doc)
				if err != nil {
					return err
				}
				return writeBytes(cmd, out)
			}
			return writeBytes(cmd, []byte(report.TextBrief(doc)))
		},
	}
	cmd.Flags().StringVar(&rev, "rev", "", "explicit git revision to analyze (default from config, normally HEAD)")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text or json")
	cmd.Flags().StringArrayVar(&axes, "axis", nil, "restrict to axis (repeatable or comma-separated); default all eight axes")
	cmd.Flags().IntVar(&top, "top", report.DefaultBriefTop, fmt.Sprintf("maximum global targets to include (1-%d)", report.MaxBriefTop))
	return cmd
}
