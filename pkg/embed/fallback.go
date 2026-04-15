package embed

import (
	"context"
	"fmt"
)

// FallbackProvider tries primary first; falls back to secondary on error.
type FallbackProvider struct {
	primary  Provider
	fallback Provider
}

// NewFallbackProvider wraps two providers with automatic failover.
func NewFallbackProvider(primary, fallback Provider) *FallbackProvider {
	return &FallbackProvider{primary: primary, fallback: fallback}
}

// Embed tries primary; on failure uses fallback.
func (p *FallbackProvider) Embed(ctx context.Context, text string) ([]float32, error) {
	vec, err := p.primary.Embed(ctx, text)
	if err == nil {
		return vec, nil
	}
	vec2, err2 := p.fallback.Embed(ctx, text)
	if err2 != nil {
		return nil, fmt.Errorf("primary (%w); fallback (%v)", err, err2)
	}
	return vec2, nil
}

// Dims returns the primary provider's dimension count.
func (p *FallbackProvider) Dims() int { return p.primary.Dims() }
