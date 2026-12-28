package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Cache is a content-addressed LLM response cache rooted at Dir.
type Cache struct {
	Dir string
}

// CacheKey identifies a cached response by (prompt_version, model, input_hash,
// schema_version). It returns a lowercase sha256 hex digest used as filename.
func CacheKey(promptVersion, model, inputHash, schemaVersion string) string {
	b, _ := json.Marshal([]string{promptVersion, model, inputHash, schemaVersion})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// CacheEntry is the stored cache record. It repeats the key tuple so replay can
// verify that the file matches the requested configuration.
type CacheEntry struct {
	Key           string `json:"key"`
	PromptVersion string `json:"prompt_version"`
	Model         string `json:"model"`
	InputHash     string `json:"input_hash"`
	SchemaVersion string `json:"schema_version"`
	PromptHash    string `json:"prompt_hash"`
	Content       string `json:"content"`
}

// NewCache returns a cache rooted at dir.
func NewCache(dir string) *Cache {
	return &Cache{Dir: dir}
}

func (c *Cache) path(key string) string {
	return filepath.Join(c.Dir, key+".json")
}

// Get returns a cached response content when the entry exists and matches the
// requested key tuple and prompt hash. A stale entry is treated as a miss; a
// corrupt entry is an error so replay never silently fabricates.
func (c *Cache) Get(key string, want CacheEntry) (string, bool, error) {
	if c == nil || c.Dir == "" {
		return "", false, nil
	}
	data, err := os.ReadFile(c.path(key))
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("read LLM cache entry: %w", err)
	}
	var got CacheEntry
	if err := json.Unmarshal(data, &got); err != nil {
		return "", false, fmt.Errorf("corrupt LLM cache entry %s: %w", key, err)
	}
	if got.Key != key || got.PromptVersion != want.PromptVersion || got.Model != want.Model ||
		got.InputHash != want.InputHash || got.SchemaVersion != want.SchemaVersion ||
		(want.PromptHash != "" && got.PromptHash != want.PromptHash) {
		return "", false, nil
	}
	return got.Content, true, nil
}

// Put stores a cache entry atomically (temp file + rename).
func (c *Cache) Put(key string, entry CacheEntry) error {
	if c == nil || c.Dir == "" {
		return nil
	}
	entry.Key = key
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return fmt.Errorf("create LLM cache dir: %w", err)
	}
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(c.Dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create LLM cache temp file: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, c.path(key)); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}
