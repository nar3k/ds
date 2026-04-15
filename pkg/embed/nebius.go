package embed

import (
	"context"
	"fmt"

	openai "github.com/sashabaranov/go-openai"
)

// NebiusProvider calls the Nebius AI embedding API (OpenAI-compatible).
type NebiusProvider struct {
	client *openai.Client
	model  string
	dims   int
}

// NewNebiusProvider creates a Nebius embedding provider.
// baseURL should be the Nebius AI API base URL (e.g. https://api.studio.nebius.ai/v1).
func NewNebiusProvider(apiKey, baseURL, model string) *NebiusProvider {
	cfg := openai.DefaultConfig(apiKey)
	cfg.BaseURL = baseURL
	client := openai.NewClientWithConfig(cfg)
	return &NebiusProvider{
		client: client,
		model:  model,
		dims:   4096, // BAAI/bge-en-icl default; updated on first call
	}
}

// Embed returns the embedding vector for text using Nebius AI.
func (p *NebiusProvider) Embed(ctx context.Context, text string) ([]float32, error) {
	resp, err := p.client.CreateEmbeddings(ctx, openai.EmbeddingRequestStrings{
		Input: []string{text},
		Model: openai.EmbeddingModel(p.model),
	})
	if err != nil {
		return nil, fmt.Errorf("nebius embed: %w", err)
	}
	if len(resp.Data) == 0 {
		return nil, fmt.Errorf("nebius embed: empty response")
	}
	vec := resp.Data[0].Embedding
	if len(vec) > 0 {
		p.dims = len(vec)
	}
	return vec, nil
}

// Dims returns the expected embedding dimensions.
func (p *NebiusProvider) Dims() int { return p.dims }
