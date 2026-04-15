// Package embed provides embedding providers for converting text to vectors.
// Nebius AI is the primary provider; Ollama is the local fallback.
package embed

import "context"

// Provider converts text into a dense float32 embedding vector.
type Provider interface {
	// Embed returns the embedding vector for the given text.
	Embed(ctx context.Context, text string) ([]float32, error)
	// Dims returns the number of dimensions in the embedding vector.
	Dims() int
}

// Config holds configuration for both embedding providers.
type Config struct {
	// Nebius (primary)
	NebiusAPIKey  string
	NebiusBaseURL string // default: https://api.studio.nebius.ai/v1
	NebiusModel   string // default: BAAI/bge-en-icl

	// Ollama (local fallback)
	OllamaBaseURL string // default: http://localhost:11434
	OllamaModel   string // default: nomic-embed-text
}

// New creates a Provider using Nebius as primary and Ollama as fallback.
// If no Nebius API key is set, Ollama is used directly.
func New(cfg Config) Provider {
	ollamaURL := cfg.OllamaBaseURL
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}
	ollamaModel := cfg.OllamaModel
	if ollamaModel == "" {
		ollamaModel = "nomic-embed-text"
	}
	fallback := NewOllamaProvider(ollamaURL, ollamaModel)

	if cfg.NebiusAPIKey == "" {
		return fallback
	}

	baseURL := cfg.NebiusBaseURL
	if baseURL == "" {
		baseURL = "https://api.studio.nebius.ai/v1"
	}
	model := cfg.NebiusModel
	if model == "" {
		model = "BAAI/bge-en-icl"
	}
	primary := NewNebiusProvider(cfg.NebiusAPIKey, baseURL, model)
	return NewFallbackProvider(primary, fallback)
}
