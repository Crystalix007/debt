package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Crystalix007/debt/internal/analyze"
	"github.com/Crystalix007/debt/internal/report"
)

func newScanCmd(configFile *string) *cobra.Command {
	var (
		rev           string
		format        string
		axes          []string
		composite     bool
		llm           bool
		llmCache      string
		fullHistory   bool
		historyWindow int
	)
	cmd := &cobra.Command{
		Use:   "scan [PATH]",
		Short: "Scan a repository revision and report the eight-axis debt vector",
		Long: "Scan a git repository at an explicit revision (default HEAD, committed tree only) or a plain directory. " +
			"Output is deterministic JSON (--format json) or a text/Markdown rendering of the same model.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "text", "json", "md"); err != nil {
				return err
			}
			opts := scanOptions(defaultPath(args), rev, *configFile, axes, composite, llm, fullHistory, historyWindow, 0)
			opts.LLMCacheDir = llmCache
			res, err := analyze.Run(opts)
			if err != nil {
				return err
			}
			out, err := renderReport(format, *res.Report)
			if err != nil {
				return err
			}
			return writeBytes(cmd, out)
		},
	}
	cmd.Flags().StringVar(&rev, "rev", "", "explicit git revision to analyze (default from config, normally HEAD)")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text, json or md")
	cmd.Flags().StringArrayVar(&axes, "axis", nil, "restrict to axis (repeatable or comma-separated); default all eight axes")
	cmd.Flags().BoolVar(&composite, "composite", false, "include the optional human-only composite rollup (off by default)")
	cmd.Flags().BoolVar(&llm, "llm", false, "request optional advisory LLM evidence (requires DEBT_LLM_BASE_URL, DEBT_LLM_API_KEY, DEBT_LLM_MODEL; cached, cited, never in deterministic scores)")
	cmd.Flags().StringVar(&llmCache, "llm-cache", "", "LLM response cache directory (default DEBT_LLM_CACHE_DIR or .debt-llm-cache)")
	cmd.Flags().BoolVar(&fullHistory, "full-history", false, "traverse all parents instead of first-parent only (never --all)")
	cmd.Flags().IntVar(&historyWindow, "history-window", 0, "number of commits in the history window (0 = config)")
	return cmd
}

func newReportCmd(configFile *string) *cobra.Command {
	var (
		rev       string
		format    string
		axes      []string
		composite bool
	)
	cmd := &cobra.Command{
		Use:   "report [PATH]",
		Short: "Render the full debt report (Markdown by default)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "md", "json", "text"); err != nil {
				return err
			}
			res, err := analyze.Run(scanOptions(defaultPath(args), rev, *configFile, axes, composite, false, false, 0, 0))
			if err != nil {
				return err
			}
			out, err := renderReport(format, *res.Report)
			if err != nil {
				return err
			}
			return writeBytes(cmd, out)
		},
	}
	cmd.Flags().StringVar(&rev, "rev", "", "explicit git revision to analyze (default HEAD)")
	cmd.Flags().StringVar(&format, "format", "md", "output format: md, json or text")
	cmd.Flags().StringArrayVar(&axes, "axis", nil, "restrict to axis (repeatable or comma-separated)")
	cmd.Flags().BoolVar(&composite, "composite", false, "include the optional human-only composite rollup (off by default)")
	return cmd
}

func newTargetsCmd(configFile *string) *cobra.Command {
	var (
		rev    string
		format string
		axes   []string
		top    int
	)
	cmd := &cobra.Command{
		Use:   "targets [PATH]",
		Short: "Rank remediation targets by severity × exposure × confidence",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "text", "json"); err != nil {
				return err
			}
			if top <= 0 {
				return fmt.Errorf("--top must be positive")
			}
			res, err := analyze.Run(scanOptions(defaultPath(args), rev, *configFile, axes, false, false, false, 0, top))
			if err != nil {
				return err
			}
			doc := report.BuildTargetsDocument(*res.Report, top)
			if format == "json" {
				out, err := report.JSONTargets(doc)
				if err != nil {
					return err
				}
				return writeBytes(cmd, out)
			}
			return writeBytes(cmd, []byte(report.TextTargets(doc)))
		},
	}
	cmd.Flags().StringVar(&rev, "rev", "", "explicit git revision to analyze (default HEAD)")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text or json")
	cmd.Flags().StringArrayVar(&axes, "axis", nil, "restrict to axis (repeatable or comma-separated)")
	cmd.Flags().IntVar(&top, "top", 10, "maximum targets per axis")
	return cmd
}
