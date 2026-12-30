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
		out    string
	)
	cmd := &cobra.Command{
		Use:   "history [PATH]",
		Short: "Sweep first-parent commit history and report the debt trend",
		Long: "Sweep an explicit revision's first-parent chain in chronological order (never --all; jj keep refs are excluded). " +
			"Every Nth commit (plus the tip) is scanned with the same snapshot, signal and scoring code as `debt scan`. " +
			"Output is a deterministic debt.history/v1 document with eight-axis vectors, Theil-Sen trends and accretion events.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "text", "json"); err != nil {
				return err
			}
			if stride < 1 {
				return fmt.Errorf("--stride must be at least 1")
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
			if format == "json" {
				data, err = report.JSONHistory(*doc)
			} else {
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
	cmd.Flags().StringVar(&format, "format", "text", "output format: text or json")
	cmd.Flags().StringVar(&out, "out", "", "write output to FILE instead of stdout")
	return cmd
}
