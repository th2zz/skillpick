package index

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// VectorEmbedder produces dense vector embeddings for text batches.
type VectorEmbedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// OpenAIEmbedder calls an OpenAI-compatible /v1/embeddings HTTP endpoint.
type OpenAIEmbedder struct {
	BaseURL string
	APIKey  string
	Model   string
	Client  *http.Client
}

// Embed requests embeddings for the given texts.
func (e *OpenAIEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	base := e.BaseURL
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	model := e.Model
	if model == "" {
		model = "text-embedding-3-small"
	}
	body, err := json.Marshal(map[string]any{
		"model": model,
		"input": texts,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if e.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.APIKey)
	}
	client := e.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("embeddings HTTP %d: %s", resp.StatusCode, string(respBytes))
	}
	var parsed struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, err
	}
	out := make([][]float32, len(texts))
	for _, item := range parsed.Data {
		if item.Index >= 0 && item.Index < len(out) {
			out[item.Index] = item.Embedding
		}
	}
	return out, nil
}

// OllamaEmbedder calls a local Ollama /api/embed endpoint.
type OllamaEmbedder struct {
	BaseURL string
	Model   string
	Client  *http.Client
}

// Embed requests embeddings from a local Ollama server.
func (e *OllamaEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	base := e.BaseURL
	if base == "" {
		base = "http://127.0.0.1:11434"
	}
	model := e.Model
	if model == "" {
		model = "nomic-embed-text"
	}
	body, err := json.Marshal(map[string]any{
		"model": model,
		"input": texts,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := e.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ollama embed HTTP %d: %s", resp.StatusCode, string(respBytes))
	}
	var parsed struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, err
	}
	return parsed.Embeddings, nil
}

// CachedEmbedder caches embeddings by SHA-256 content hash on disk.
type CachedEmbedder struct {
	Inner     VectorEmbedder
	CacheFile string

	mu      sync.Mutex
	vectors map[string][]float32
	loaded  bool
}

// Embed returns cached embeddings when present and fetches missing ones from Inner.
func (c *CachedEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	c.mu.Lock()
	if !c.loaded {
		c.vectors = make(map[string][]float32)
		if c.CacheFile != "" {
			if raw, err := os.ReadFile(c.CacheFile); err == nil {
				_ = json.Unmarshal(raw, &c.vectors)
			}
		}
		c.loaded = true
	}

	hashes := make([]string, len(texts))
	var missingIdx []int
	var missingTexts []string
	for i, t := range texts {
		sum := sha256.Sum256([]byte(t))
		h := hex.EncodeToString(sum[:])
		hashes[i] = h
		if _, ok := c.vectors[h]; !ok {
			missingIdx = append(missingIdx, i)
			missingTexts = append(missingTexts, t)
		}
	}
	c.mu.Unlock()

	if len(missingTexts) > 0 {
		fetched, err := c.Inner.Embed(ctx, missingTexts)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		for k, vec := range fetched {
			if k < len(missingIdx) {
				c.vectors[hashes[missingIdx[k]]] = vec
			}
		}
		if c.CacheFile != "" {
			_ = os.MkdirAll(filepath.Dir(c.CacheFile), 0o755)
			if raw, err := json.Marshal(c.vectors); err == nil {
				_ = os.WriteFile(c.CacheFile, raw, 0o644)
			}
		}
		c.mu.Unlock()
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([][]float32, len(texts))
	for i, h := range hashes {
		out[i] = c.vectors[h]
	}
	return out, nil
}

// CosineSimilarity computes cosine similarity between two dense float32 vectors.
func CosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		fa := float64(a[i])
		fb := float64(b[i])
		dot += fa * fb
		na += fa * fa
		nb += fb * fb
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
