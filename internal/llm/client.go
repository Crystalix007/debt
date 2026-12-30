package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/Crystalix007/debt/internal/model"
)

const (
	maxResponseBytes = 2 << 20
	maxErrorSnippet  = 200
)

// ChatMessage is one OpenAI-compatible chat message.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type       string          `json:"type"`
	JSONSchema *jsonSchemaSpec `json:"json_schema,omitempty"`
}

type jsonSchemaSpec struct {
	Name   string         `json:"name"`
	Strict bool           `json:"strict"`
	Schema map[string]any `json:"schema"`
}

type chatRequest struct {
	Model          string         `json:"model"`
	Temperature    float64        `json:"temperature"`
	Messages       []ChatMessage  `json:"messages"`
	ResponseFormat responseFormat `json:"response_format"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// Client is an OpenAI-compatible chat-completions client with a cache.
type Client struct {
	cfg   Config
	http  *http.Client
	cache *Cache
}

// NewClient builds a client from a resolved Config.
func NewClient(cfg Config) *Client {
	return &Client{
		cfg:   cfg,
		http:  &http.Client{Timeout: cfg.Timeout},
		cache: NewCache(cfg.CacheDir),
	}
}

// ChatCompletionsURL derives the chat-completions endpoint from a base URL.
func ChatCompletionsURL(base string) (string, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("invalid LLM base URL")
	}
	p := strings.TrimRight(u.Path, "/")
	switch {
	case strings.HasSuffix(p, "/chat/completions"):
	case strings.HasSuffix(p, "/v1"):
		u.Path = p + "/chat/completions"
	default:
		u.Path = p + "/v1/chat/completions"
	}
	return u.String(), nil
}

func advisoryJSONSchema() map[string]any {
	axisEnum := make([]string, len(model.Axes))
	copy(axisEnum, model.Axes)
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"abstain", "observations"},
		"properties": map[string]any{
			"abstain": map[string]any{"type": "boolean"},
			"observations": map[string]any{
				"type":     "array",
				"maxItems": maxClaims,
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required": []string{
						"unit_id", "axis", "claim", "severity", "confidence", "citations",
					},
					"properties": map[string]any{
						"unit_id":      map[string]any{"type": "string"},
						"axis":         map[string]any{"type": "string", "enum": axisEnum},
						"subdimension": map[string]any{"type": "string"},
						"claim":        map[string]any{"type": "string"},
						"severity":     map[string]any{"type": "number", "minimum": 0, "maximum": 1},
						"confidence":   map[string]any{"type": "number", "minimum": 0, "maximum": 1},
						"citations": map[string]any{
							"type":     "array",
							"minItems": 1,
							"maxItems": maxCitations,
							"items": map[string]any{
								"type":                 "object",
								"additionalProperties": false,
								"required":             []string{"path", "line"},
								"properties": map[string]any{
									"path":         map[string]any{"type": "string"},
									"line":         map[string]any{"type": "integer", "minimum": 0},
									"snippet_hash": map[string]any{"type": "string"},
								},
							},
						},
					},
				},
			},
		},
	}
}

// Complete sends one chat-completions request or replays a cached response.
// It returns the assistant content JSON string and whether the cache was used.
// Credentials are never included in returned errors.
func (c *Client) Complete(ctx context.Context, systemPrompt, userPrompt, promptHash, inputHash string) (string, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key := CacheKey(c.cfg.PromptVersion, c.cfg.Model, inputHash, c.cfg.SchemaVersion)
	want := CacheEntry{
		PromptVersion: c.cfg.PromptVersion,
		Model:         c.cfg.Model,
		InputHash:     inputHash,
		SchemaVersion: c.cfg.SchemaVersion,
		PromptHash:    promptHash,
	}
	if content, ok, err := c.cache.Get(key, want); err != nil {
		return "", false, err
	} else if ok {
		return content, true, nil
	}

	endpoint, err := ChatCompletionsURL(c.cfg.BaseURL)
	if err != nil {
		return "", false, err
	}
	reqBody := chatRequest{
		Model:       c.cfg.Model,
		Temperature: 0,
		Messages: []ChatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		ResponseFormat: responseFormat{
			Type: "json_schema",
			JSONSchema: &jsonSchemaSpec{
				Name:   "debt_llm_advisory",
				Strict: true,
				Schema: advisoryJSONSchema(),
			},
		},
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", false, fmt.Errorf("build LLM request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("LLM request to %s failed: %w", endpoint, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return "", false, fmt.Errorf("read LLM response: %w", err)
	}
	if len(body) > maxResponseBytes {
		return "", false, fmt.Errorf("LLM response exceeds %d bytes", maxResponseBytes)
	}
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("LLM endpoint returned HTTP %d: %s", resp.StatusCode, snippet(body))
	}
	var envelope chatResponse
	if err := json.Unmarshal(body, &envelope); err != nil {
		return "", false, fmt.Errorf("parse LLM response envelope: %w", err)
	}
	if envelope.Error != nil && envelope.Error.Message != "" {
		return "", false, fmt.Errorf("LLM endpoint error: %s", sanitizeText(envelope.Error.Message, maxErrorSnippet))
	}
	if len(envelope.Choices) == 0 {
		return "", false, fmt.Errorf("LLM response has no choices")
	}
	content := strings.TrimSpace(envelope.Choices[0].Message.Content)
	if content == "" {
		return "", false, fmt.Errorf("LLM response has empty message content")
	}
	entry := want
	entry.Content = content
	if err := c.cache.Put(key, entry); err != nil {
		return "", false, err
	}
	return content, false, nil
}

func snippet(body []byte) string {
	return sanitizeText(string(body), maxErrorSnippet)
}

func sanitizeText(s string, max int) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if len(s) > max {
		s = s[:max] + "..."
	}
	return s
}
