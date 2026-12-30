package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/Crystalix007/debt/internal/analyze"
	"github.com/Crystalix007/debt/internal/report"
	"github.com/Crystalix007/debt/internal/score"
)

func newExplainCmd(configFile *string) *cobra.Command {
	var (
		rev    string
		unit   string
		file   string
		format string
		axes   []string
	)
	cmd := &cobra.Command{
		Use:   "explain [PATH]",
		Short: "Explain the signal decomposition of one unit or source location",
		Long: "Explain one unit by ID (--unit) or resolve a repo-relative file reference (--file PATH[:LINE]). " +
			"Each observation is shown with raw value, normalization, coverage, confidence and evidence.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "text", "json", "md"); err != nil {
				return err
			}
			if (unit == "") == (file == "") {
				return fmt.Errorf("explain requires exactly one of --unit or --file")
			}
			res, err := analyze.Run(scanOptions(defaultPath(args), rev, *configFile, axes, false, false, false, 0, 0))
			if err != nil {
				return err
			}
			unitID := unit
			if file != "" {
				unitID, err = score.ResolveUnitRef(res.Report, file)
				if err != nil {
					return err
				}
			}
			exp, err := score.Explain(res.Report, res.Stats, unitID)
			if err != nil {
				return err
			}
			switch format {
			case "json":
				out, err := report.JSONExplain(*exp)
				if err != nil {
					return err
				}
				return writeBytes(cmd, out)
			case "md":
				return writeBytes(cmd, []byte(report.MarkdownExplain(*exp)))
			default:
				return writeBytes(cmd, []byte(report.TextExplain(*exp)))
			}
		},
	}
	cmd.Flags().StringVar(&rev, "rev", "", "explicit git revision to analyze (default HEAD)")
	cmd.Flags().StringVar(&unit, "unit", "", "unit ID to explain (see report JSON units)")
	cmd.Flags().StringVar(&file, "file", "", "repo-relative PATH or PATH:LINE to resolve to a unit")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text, json or md")
	cmd.Flags().StringArrayVar(&axes, "axis", nil, "restrict to axis (repeatable or comma-separated)")
	return cmd
}

func newDiffCmd(configFile *string) *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "diff [PATH] REV_A [REV_B]",
		Short: "Compare the debt vector of two revisions",
		Long: "Compare two explicit revisions. REV_B defaults to HEAD. " +
			"The first argument is treated as PATH only when it names an existing directory.",
		Args: cobra.RangeArgs(1, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "text", "json", "md"); err != nil {
				return err
			}
			path, revA, revB, err := parseDiffArgs(args)
			if err != nil {
				return err
			}
			diff, err := analyze.RunDiff(scanOptions(path, "", *configFile, nil, false, false, false, 0, 0), revA, revB)
			if err != nil {
				return err
			}
			switch format {
			case "json":
				out, err := report.JSONDiff(*diff)
				if err != nil {
					return err
				}
				return writeBytes(cmd, out)
			case "md":
				return writeBytes(cmd, []byte(report.MarkdownDiff(*diff)))
			default:
				return writeBytes(cmd, []byte(report.TextDiff(*diff)))
			}
		},
	}
	cmd.Flags().StringVar(&format, "format", "text", "output format: text, json or md")
	return cmd
}

func parseDiffArgs(args []string) (path, revA, revB string, err error) {
	path = "."
	switch len(args) {
	case 1:
		revA = args[0]
	case 2:
		if isDir(args[0]) {
			path = args[0]
			revA = args[1]
		} else {
			revA = args[0]
			revB = args[1]
		}
	case 3:
		path = args[0]
		revA = args[1]
		revB = args[2]
	default:
		return "", "", "", fmt.Errorf("diff expects [PATH] REV_A [REV_B]")
	}
	if isDir(revA) && revB == "" {
		return "", "", "", fmt.Errorf("diff requires REV_A; %q is a directory (usage: debt diff [PATH] REV_A [REV_B])", revA)
	}
	return path, revA, revB, nil
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
