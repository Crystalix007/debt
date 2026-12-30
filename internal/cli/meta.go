package cli

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Crystalix007/debt/internal/config"
	"github.com/Crystalix007/debt/internal/report"
	"github.com/Crystalix007/debt/internal/signals"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Initialize, validate or show .debt.toml configuration",
	}
	cmd.AddCommand(newConfigInitCmd(), newConfigValidateCmd(), newConfigShowCmd())
	return cmd
}

func newConfigInitCmd() *cobra.Command {
	var (
		file  string
		force bool
	)
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write a default .debt.toml",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := config.Init(file, force); err != nil {
				return err
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "wrote %s\n", file)
			return err
		},
	}
	cmd.Flags().StringVar(&file, "file", config.FileName, "configuration file path")
	cmd.Flags().BoolVar(&force, "force", false, "overwrite an existing configuration file")
	return cmd
}

func newConfigValidateCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Validate a .debt.toml file",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, found, err := config.Load(file)
			if err != nil {
				return err
			}
			if !found {
				return fmt.Errorf("config file %q not found", file)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "ok %s\nconfig_hash: %s\n", file, cfg.Hash())
			return err
		},
	}
	cmd.Flags().StringVar(&file, "file", config.FileName, "configuration file path")
	return cmd
}

func newConfigShowCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "show",
		Short: "Show the effective configuration and its hash",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, found, err := config.Load(file)
			if err != nil {
				return err
			}
			source := file
			if !found {
				source = "defaults"
			}
			doc := struct {
				Source     string        `json:"source"`
				ConfigHash string        `json:"config_hash"`
				Config     config.Config `json:"config"`
			}{
				Source:     source,
				ConfigHash: cfg.Hash(),
				Config:     cfg,
			}
			b, err := json.MarshalIndent(doc, "", "  ")
			if err != nil {
				return err
			}
			return writeBytes(cmd, append(b, '\n'))
		},
	}
	cmd.Flags().StringVar(&file, "file", config.FileName, "configuration file path")
	return cmd
}

func newMetricsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "metrics",
		Short: "Inspect the deterministic signal registry",
	}
	var format string
	list := &cobra.Command{
		Use:   "list",
		Short: "List all signals with axis, direction, normalization and confidence",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "text", "json"); err != nil {
				return err
			}
			if err := signals.Validate(); err != nil {
				return fmt.Errorf("signal registry invalid: %w", err)
			}
			defs := signals.Definitions()
			if format == "json" {
				out, err := report.JSONMetrics(defs)
				if err != nil {
					return err
				}
				return writeBytes(cmd, out)
			}
			return writeBytes(cmd, []byte(report.TextMetrics(defs)))
		},
	}
	list.Flags().StringVar(&format, "format", "text", "output format: text or json")
	cmd.AddCommand(list)
	return cmd
}

func newVersionCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print analyzer and schema versions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format, "text", "json"); err != nil {
				return err
			}
			if format == "json" {
				out, err := report.JSONVersion()
				if err != nil {
					return err
				}
				return writeBytes(cmd, out)
			}
			return writeBytes(cmd, []byte(report.TextVersion()))
		},
	}
	cmd.Flags().StringVar(&format, "format", "text", "output format: text or json")
	return cmd
}
