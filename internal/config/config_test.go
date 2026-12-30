package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/config"
)

func TestDefaultValidateAndHashDeterministic(t *testing.T) {
	c := config.Default()
	require.NoError(t, c.Validate())
	h1 := c.Hash()
	h2 := c.Hash()
	assert.Equal(t, h1, h2)
	assert.True(t, strings.HasPrefix(h1, "sha256:"))
	assert.Len(t, h1, len("sha256:")+64)

	c2 := config.Default()
	c2.Scan.HistoryWindow = 7
	require.NoError(t, c2.Validate())
	assert.NotEqual(t, h1, c2.Hash())

	c3 := config.Default()
	c3.Scan.Exclude = []string{"node_modules", "vendor", ".git"}
	assert.NotEqual(t, h1, c3.Hash())
}

func TestInitLoadRoundTripAndForce(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, config.FileName)
	require.NoError(t, config.Init(file, false))
	assert.Error(t, config.Init(file, false))
	require.NoError(t, config.Init(file, true))

	cfg, found, err := config.Load(file)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, config.Default(), cfg)
	assert.Equal(t, config.Default().Hash(), cfg.Hash())
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	cfg, found, err := config.Load(filepath.Join(t.TempDir(), "absent.toml"))
	require.NoError(t, err)
	assert.False(t, found)
	assert.Equal(t, config.Default(), cfg)
}

func TestLoadRejectsInvalidConfig(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"unknown key", "[scan]\nrev = \"HEAD\"\nmystery = 1\n", "unknown config keys"},
		{"bad window", "[scan]\nhistory_window = 0\n", "history_window"},
		{"bad rev", "[scan]\nrev = \"-n1\"\n", "scan.rev"},
		{"empty exclude", "[scan]\nexclude = [\"\"]\n", "exclude"},
		{"empty env", "[llm]\napi_key_env = \"\"\n", "api_key_env"},
		{"bad toml", "[scan\n", "parse"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "bad.toml")
			require.NoError(t, os.WriteFile(file, []byte(tc.body), 0o644))
			_, _, err := config.Load(file)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestLoadForScanDiscoveryAndExplicit(t *testing.T) {
	dir := t.TempDir()
	cfg, source, found, err := config.LoadForScan(dir, "")
	require.NoError(t, err)
	assert.False(t, found)
	assert.Equal(t, "defaults", source)
	assert.Equal(t, config.Default(), cfg)

	require.NoError(t, os.WriteFile(filepath.Join(dir, config.FileName), []byte("[scan]\nhistory_window = 7\n"), 0o644))
	cfg, source, found, err = config.LoadForScan(dir, "")
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, filepath.Join(dir, config.FileName), source)
	assert.Equal(t, 7, cfg.Scan.HistoryWindow)

	_, _, _, err = config.LoadForScan(dir, filepath.Join(dir, "missing.toml"))
	assert.Error(t, err)
}
