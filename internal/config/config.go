// Package config loads, validates, shows and initializes optional .debt.toml
// configuration. Environment credentials are referenced by variable name only
// and are never read, logged or persisted here; the LLM layer is a later slice.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/Crystalix007/debt/internal/model"
	"github.com/Crystalix007/debt/internal/vcs"
)

// FileName is the default configuration file name looked up at the scan root.
const FileName = ".debt.toml"

// Config is the effective analyzer configuration.
type Config struct {
	Scan ScanConfig `toml:"scan"`
	LLM  LLMConfig  `toml:"llm"`
}

// ScanConfig controls snapshotting and deterministic analysis.
type ScanConfig struct {
	Rev                 string   `toml:"rev"`
	HistoryWindow       int      `toml:"history_window"`
	FullHistory         bool     `toml:"full_history"`
	Exclude             []string `toml:"exclude"`
	MaxReadBytes        int64    `toml:"max_read_bytes"`
	LargeThresholdBytes int64    `toml:"large_threshold_bytes"`
}

// LLMConfig holds placeholder environment variable names for the optional LLM
// layer. The layer is off by default and makes no calls in this slice.
type LLMConfig struct {
	Enabled    bool   `toml:"enabled"`
	BaseURLEnv string `toml:"base_url_env"`
	APIKeyEnv  string `toml:"api_key_env"`
	ModelEnv   string `toml:"model_env"`
}

// Default returns the default configuration.
func Default() Config {
	return Config{
		Scan: ScanConfig{
			Rev:                 "HEAD",
			HistoryWindow:       100,
			FullHistory:         false,
			Exclude:             []string{".git", "vendor", "node_modules"},
			MaxReadBytes:        2 << 20,
			LargeThresholdBytes: 1 << 20,
		},
		LLM: LLMConfig{
			Enabled:    false,
			BaseURLEnv: "DEBT_LLM_BASE_URL",
			APIKeyEnv:  "DEBT_LLM_API_KEY",
			ModelEnv:   "DEBT_LLM_MODEL",
		},
	}
}

// Hash returns the deterministic config hash "sha256:<hex>" over canonical JSON.
func (c Config) Hash() string {
	b, err := json.Marshal(c)
	if err != nil {
		// Config contains only marshalable fields; this is unreachable.
		panic("config: marshal failed: " + err.Error())
	}
	return model.HashBytes(b)
}

// Validate checks configuration invariants.
func (c Config) Validate() error {
	if err := vcs.ValidateRev(c.Scan.Rev); err != nil {
		return fmt.Errorf("scan.rev: %w", err)
	}
	if c.Scan.HistoryWindow < 1 || c.Scan.HistoryWindow > 10000 {
		return fmt.Errorf("scan.history_window must be between 1 and 10000, got %d", c.Scan.HistoryWindow)
	}
	if c.Scan.MaxReadBytes < 1024 || c.Scan.MaxReadBytes > 64<<20 {
		return fmt.Errorf("scan.max_read_bytes must be between 1024 and 67108864, got %d", c.Scan.MaxReadBytes)
	}
	if c.Scan.LargeThresholdBytes < 1024 || c.Scan.LargeThresholdBytes > 256<<20 {
		return fmt.Errorf("scan.large_threshold_bytes must be between 1024 and 268435456, got %d", c.Scan.LargeThresholdBytes)
	}
	for i, pat := range c.Scan.Exclude {
		if strings.TrimSpace(pat) == "" {
			return fmt.Errorf("scan.exclude[%d] must not be empty", i)
		}
		if filepath.IsAbs(pat) {
			return fmt.Errorf("scan.exclude[%d] %q must be repo-relative", i, pat)
		}
	}
	for _, env := range []struct{ name, val string }{
		{"llm.base_url_env", c.LLM.BaseURLEnv},
		{"llm.api_key_env", c.LLM.APIKeyEnv},
		{"llm.model_env", c.LLM.ModelEnv},
	} {
		if strings.TrimSpace(env.val) == "" {
			return fmt.Errorf("%s must not be empty", env.name)
		}
		if strings.ContainsAny(env.val, "=\x00") {
			return fmt.Errorf("%s %q is not a valid environment variable name", env.name, env.val)
		}
	}
	return nil
}

// Load reads a configuration file. If the file does not exist, defaults are
// returned with found=false. Unknown keys are rejected.
func Load(file string) (cfg Config, found bool, err error) {
	cfg = Default()
	data, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			if err := cfg.Validate(); err != nil {
				return Config{}, false, err
			}
			return cfg, false, nil
		}
		return Config{}, false, err
	}
	md, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return Config{}, true, fmt.Errorf("parse %s: %w", file, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, 0, len(undecoded))
		for _, k := range undecoded {
			keys = append(keys, k.String())
		}
		return Config{}, true, fmt.Errorf("unknown config keys in %s: %s", file, strings.Join(keys, ", "))
	}
	if cfg.Scan.Exclude == nil {
		cfg.Scan.Exclude = Default().Scan.Exclude
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, true, fmt.Errorf("%s: %w", file, err)
	}
	return cfg, true, nil
}

// LoadForScan resolves the effective configuration for a scan path. An explicit
// file must exist; otherwise <scanPath>/.debt.toml is used when present.
func LoadForScan(scanPath, explicitFile string) (cfg Config, source string, found bool, err error) {
	if explicitFile != "" {
		cfg, found, err = Load(explicitFile)
		if err != nil {
			return Config{}, explicitFile, found, err
		}
		if !found {
			return Config{}, explicitFile, false, fmt.Errorf("config file %q not found", explicitFile)
		}
		return cfg, explicitFile, true, nil
	}
	candidate := filepath.Join(scanPath, FileName)
	cfg, found, err = Load(candidate)
	if err != nil {
		return Config{}, candidate, found, err
	}
	if found {
		return cfg, candidate, true, nil
	}
	return cfg, "defaults", false, nil
}

// DefaultTOML is the template written by `debt config init`.
func DefaultTOML() string {
	d := Default()
	return fmt.Sprintf(`# .debt.toml — optional configuration for the debt analyzer.
# Flags override these values. No secrets belong in this file; the LLM layer is
# off by default and reads credentials only from the named environment variables.

[scan]
# Explicit git revision to analyze. The analyzer never uses --all.
rev = %q
# Number of commits traversed for history signals.
history_window = %d
# Traverse all parents instead of first-parent only.
full_history = %v
# Repo-relative directory prefixes or globs excluded from analysis.
exclude = [%s]
# Largest blob read in full; larger blobs are inspected by leading bytes only.
max_read_bytes = %d
# Files at or above this size are flagged as large committed artifacts.
large_threshold_bytes = %d

[llm]
# Optional, advisory, cited and cached layer. Not implemented in this slice.
enabled = %v
base_url_env = %q
api_key_env = %q
model_env = %q
`, d.Scan.Rev, d.Scan.HistoryWindow, d.Scan.FullHistory, quoteList(d.Scan.Exclude),
		d.Scan.MaxReadBytes, d.Scan.LargeThresholdBytes, d.LLM.Enabled,
		d.LLM.BaseURLEnv, d.LLM.APIKeyEnv, d.LLM.ModelEnv)
}

func quoteList(items []string) string {
	parts := make([]string, len(items))
	for i, s := range items {
		parts[i] = fmt.Sprintf("%q", s)
	}
	return strings.Join(parts, ", ")
}

// Init writes the default configuration file. It refuses to overwrite an
// existing file unless force is true.
func Init(file string, force bool) error {
	if !force {
		if _, err := os.Stat(file); err == nil {
			return fmt.Errorf("%s already exists (use --force to overwrite)", file)
		}
	}
	if dir := filepath.Dir(file); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(file, []byte(DefaultTOML()), 0o644)
}
