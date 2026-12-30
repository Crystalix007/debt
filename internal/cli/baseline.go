package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Crystalix007/debt/internal/analyze"
	"github.com/Crystalix007/debt/internal/baseline"
	"github.com/Crystalix007/debt/internal/model"
)

func newBaselineCmd(configFile *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "baseline",
		Short: "Create or check a versioned eight-axis debt baseline",
		Long: "Baselines store the per-axis debt vector (density, mass, systemic, coverage, confidence and unit counts), not a single opaque score. " +
			"`check` compares a fresh scan against the baseline and exits nonzero on regressions beyond tolerance; unknown measurements are never treated as low debt.",
	}
	cmd.AddCommand(newBaselineCreateCmd(configFile), newBaselineCheckCmd(configFile))
	return cmd
}

func newBaselineCreateCmd(configFile *string) *cobra.Command {
	var (
		file   string
		rev    string
		format string
	)
	cmd := &cobra.Command{
		Use:   "create [PATH]",
		Short: "Write a baseline from a scan of PATH at an explicit revision",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "text", "json"); err != nil {
				return err
			}
			res, err := analyze.Run(scanOptions(defaultPath(args), rev, *configFile, nil, false, false, false, 0, 0))
			if err != nil {
				return err
			}
			b := baseline.FromReport(res.Report)
			if err := baseline.Save(file, b); err != nil {
				return err
			}
			if format == "json" {
				data, err := baseline.Marshal(b)
				if err != nil {
					return err
				}
				return writeBytes(cmd, data)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "wrote %s (schema=%s commit=%s axes=%d units=%d)\n",
				file, b.SchemaVersion, b.RepoCommit, len(b.Axes), b.Units)
			return err
		},
	}
	cmd.Flags().StringVar(&file, "file", baseline.DefaultPath, "baseline file path")
	cmd.Flags().StringVar(&rev, "rev", "", "explicit git revision to scan (default config scan.rev / HEAD)")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text or json")
	return cmd
}

func newBaselineCheckCmd(configFile *string) *cobra.Command {
	var (
		file          string
		rev           string
		format        string
		tolerance     float64
		coverageFloor float64
	)
	cmd := &cobra.Command{
		Use:   "check [PATH]",
		Short: "Compare a fresh scan against a stored baseline",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "text", "json"); err != nil {
				return err
			}
			base, err := baseline.Load(file)
			if err != nil {
				return err
			}
			res, err := analyze.Run(scanOptions(defaultPath(args), rev, *configFile, nil, false, false, false, 0, 0))
			if err != nil {
				return err
			}
			doc, err := baseline.Check(*base, res.Report, baseline.Options{
				Tolerance:     tolerance,
				CoverageFloor: coverageFloor,
			})
			if err != nil {
				return err
			}
			var data []byte
			if format == "json" {
				data, err = baseline.JSON(*doc)
			} else {
				data = []byte(baseline.Text(*doc))
			}
			if err != nil {
				return err
			}
			if err := writeBytes(cmd, data); err != nil {
				return err
			}
			if !doc.Passed {
				return fmt.Errorf("baseline check failed: %d regression(s) beyond tolerance %.6f", len(doc.Regressions), tolerance)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&file, "file", baseline.DefaultPath, "baseline file path")
	cmd.Flags().StringVar(&rev, "rev", "", "explicit git revision to scan (default config scan.rev / HEAD)")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text or json")
	cmd.Flags().Float64Var(&tolerance, "tolerance", baseline.DefaultTolerance, "absolute per-axis delta allowed before a regression")
	cmd.Flags().Float64Var(&coverageFloor, "coverage-floor", model.LowCoverageFloor, "coverage below which regressions go to backlog instead of failing")
	return cmd
}
