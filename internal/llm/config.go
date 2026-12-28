// Package llm implements the optional, advisory-only LLM layer: an
// OpenAI-compatible chat-completions client configured strictly from
// environment variables, a content-addressed response cache for deterministic
// replay, strict JSON response parsing, and snapshot citation validation.
// It is off by default, never logs credentials, and its observations are
// excluded from deterministic axis aggregation and hard gates.
package llm

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment variable names and defaults.
const (
	EnvBaseURL  = "DEBT_LLM_BASE_URL"
	EnvAPIKey   = "DEBT_LLM_API_KEY"
	EnvModel    = "DEBT_LLM_MODEL"
	EnvTimeout  = "DEBT_LLM_TIMEOUT"
	EnvCacheDir = "DEBT_LLM_CACHE_DIR"

	DefaultCacheDir = ".debt-llm-cache"
	DefaultTimeout  = 30 * time.Second

	// PromptVersion and SchemaVersion are part of the cache key and observation
	// provenance. Bump them when the prompt or response schema changes.
	PromptVersion = "debt.llm.advisory/v1"
	SchemaVersion = "debt.llm.advisory.schema/v1"

	// SignalID is the advisory observation signal identifier.
	SignalID = "llm.advisory"
)

// EnvNames names the environment variables read for LLM configuration. Empty
// fields fall back to the DEBT_LLM_* defaults.
type EnvNames struct {
	BaseURL  string
	APIKey   string
	Model    string
	Timeout  string
	CacheDir string
}

// DefaultEnvNames returns the canonical DEBT_LLM_* environment variable names.
func DefaultEnvNames() EnvNames {
	return EnvNames{
		BaseURL:  EnvBaseURL,
		APIKey:   EnvAPIKey,
		Model:    EnvModel,
		Timeout:  EnvTimeout,
		CacheDir: EnvCacheDir,
	}
}

func (n EnvNames) normalized() EnvNames {
	d := DefaultEnvNames()
	if strings.TrimSpace(n.BaseURL) == "" {
		n.BaseURL = d.BaseURL
	}
	if strings.TrimSpace(n.APIKey) == "" {
		n.APIKey = d.APIKey
	}
	if strings.TrimSpace(n.Model) == "" {
		n.Model = d.Model
	}
	if strings.TrimSpace(n.Timeout) == "" {
		n.Timeout = d.Timeout
	}
	if strings.TrimSpace(n.CacheDir) == "" {
		n.CacheDir = d.CacheDir
	}
	return n
}

// Config is the resolved runtime LLM configuration. APIKey is never rendered
// into reports, errors or logs.
type Config struct {
	BaseURL       string
	APIKey        string
	Model         string
	Timeout       time.Duration
	CacheDir      string
	PromptVersion string
	SchemaVersion string
}

// ConfigFromEnv resolves LLM configuration from environment variables only.
// cacheDirOverride (e.g. a CLI flag) takes precedence over the cache env var.
// Missing required variables produce a clear error naming the variables, never
// their values.
func ConfigFromEnv(names EnvNames, cacheDirOverride string) (Config, error) {
	names = names.normalized()
	baseURL := strings.TrimSpace(os.Getenv(names.BaseURL))
	apiKey := strings.TrimSpace(os.Getenv(names.APIKey))
	model := strings.TrimSpace(os.Getenv(names.Model))
	var missing []string
	if baseURL == "" {
		missing = append(missing, names.BaseURL)
	}
	if apiKey == "" {
		missing = append(missing, names.APIKey)
	}
	if model == "" {
		missing = append(missing, names.Model)
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("LLM requested (--llm or llm.enabled) but missing required environment variables: %s", strings.Join(missing, ", "))
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Config{}, fmt.Errorf("%s must be an http(s) base URL", names.BaseURL)
	}
	timeout := DefaultTimeout
	if raw := strings.TrimSpace(os.Getenv(names.Timeout)); raw != "" {
		if d, derr := time.ParseDuration(raw); derr == nil {
			timeout = d
		} else if secs, serr := strconv.Atoi(raw); serr == nil {
			timeout = time.Duration(secs) * time.Second
		} else {
			return Config{}, fmt.Errorf("%s must be a duration (e.g. 30s) or integer seconds", names.Timeout)
		}
		if timeout <= 0 {
			return Config{}, fmt.Errorf("%s must be positive", names.Timeout)
		}
	}
	cacheDir := strings.TrimSpace(cacheDirOverride)
	if cacheDir == "" {
		cacheDir = strings.TrimSpace(os.Getenv(names.CacheDir))
	}
	if cacheDir == "" {
		cacheDir = DefaultCacheDir
	}
	return Config{
		BaseURL:       strings.TrimRight(baseURL, "/"),
		APIKey:        apiKey,
		Model:         model,
		Timeout:       timeout,
		CacheDir:      cacheDir,
		PromptVersion: PromptVersion,
		SchemaVersion: SchemaVersion,
	}, nil
}
