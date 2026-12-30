package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Crystalix007/debt/internal/history"
	"github.com/Crystalix007/debt/internal/report"
)

func newHistoryCmd(configFile *string) *cobra.Command {
	var (
		from   string
		to     string
		stride int
		format string
		axis   string
		metric string
		out    string
	)
	cmd := &cobra.Command{
		Use:   "history [PATH]",
		Short: "Sweep first-parent commit history and report the debt trend",
		Long: "Sweep an explicit revision's first-parent chain in chronological order (never --all; jj keep refs are excluded). " +
			"Every Nth commit (plus the tip) is scanned with the same snapshot, signal and scoring code as `debt scan`. " +
			"Output is a deterministic debt.history/v1 document with eight-axis vectors, Theil-Sen trends and accretion events.\n\n" +
			"Use --format csv for graph-friendly RFC 4180 rows (one row per sampled point and axis, in canonical axis order). " +
			"Narrow to one axis with --axis and one metric column with --metric; the selected metric is always column 5, " +
			"and unknown metric cells are empty (never 0). For example:\n\n" +
			"  debt history PATH --format csv --axis comprehension --metric density --out history.csv\n" +
			"  gnuplot -e \"set datafile separator ','; plot 'history.csv' using 2:5 with lines\"\n\n" +
			"Excel or Numbers can open and pivot the same CSV directly. --axis and --metric require --format csv.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "text", "json", "csv"); err != nil {
				return err
			}
			if stride < 1 {
				return fmt.Errorf("--stride must be at least 1")
			}
			if format != "csv" {
				if axis != "" {
					return fmt.Errorf("--axis requires --format csv")
				}
				if metric != "" {
					return fmt.Errorf("--metric requires --format csv")
				}
			}
			csvOpts := report.CSVHistoryOptions{Axis: axis, Metric: metric}
			if err := csvOpts.Validate(); err != nil {
				return err
			}
			doc, err := history.Run(history.Options{
				Path:       defaultPath(args),
				From:       from,
				To:         to,
				Stride:     stride,
				ConfigFile: *configFile,
			})
			if err != nil {
				return err
			}
			var data []byte
			switch format {
			case "json":
				data, err = report.JSONHistory(*doc)
			case "csv":
				data, err = report.CSVHistory(*doc, csvOpts)
			default:
				data = []byte(report.TextHistory(*doc))
			}
			if err != nil {
				return err
			}
			if out != "" {
				if dir := filepath.Dir(out); dir != "" && dir != "." {
					if err := os.MkdirAll(dir, 0o755); err != nil {
						return err
					}
				}
				return os.WriteFile(out, data, 0o644)
			}
			return writeBytes(cmd, data)
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "optional first commit on the first-parent chain (inclusive)")
	cmd.Flags().StringVar(&to, "to", "", "explicit tip revision (default config scan.rev / HEAD)")
	cmd.Flags().IntVar(&stride, "stride", 1, "sample every Nth first-parent commit (the tip is always included)")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text, json or csv")
	cmd.Flags().StringVar(&axis, "axis", "", "CSV only: restrict rows to one axis ID (default all eight)")
	cmd.Flags().StringVar(&metric, "metric", "", "CSV only: emit one metric column (density, mass or systemic)")
	cmd.Flags().StringVar(&out, "out", "", "write output to FILE instead of stdout")
	return cmd
}
