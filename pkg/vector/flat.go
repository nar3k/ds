// Package vector provides in-memory vector similarity search.
// The flat index performs exact nearest-neighbour search via cosine similarity.
// It is correct at any scale and can be replaced with an HNSW index for
// million-scale workloads without changing the Store API.
package vector

import (
	"math"
	"sort"
)

// Hit is a vector search result.
type Hit struct {
	ID    string
	Score float64 // cosine similarity in [−1, 1]
}

// CosineSimilarity returns the cosine similarity between two vectors.
// Returns 0 for mismatched or zero-norm vectors.
func CosineSimilarity(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		ai := float64(a[i])
		bi := float64(b[i])
		dot += ai * bi
		normA += ai * ai
		normB += bi * bi
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

// FlatSearch performs exact KNN search over the provided vector map.
// vectors maps document IDs to their embeddings.
// Returns up to k hits sorted by descending score.
func FlatSearch(vectors map[string][]float32, query []float32, k int) []Hit {
	hits := make([]Hit, 0, len(vectors))
	for id, vec := range vectors {
		score := CosineSimilarity(query, vec)
		hits = append(hits, Hit{ID: id, Score: score})
	}
	sort.Slice(hits, func(i, j int) bool {
		return hits[i].Score > hits[j].Score
	})
	if k > len(hits) {
		k = len(hits)
	}
	return hits[:k]
}
