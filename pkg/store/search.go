package store

import (
	"context"
	"fmt"
	"sort"

	"github.com/nar3k/ds/pkg/rbac"
	"github.com/nar3k/ds/pkg/types"
	"github.com/nar3k/ds/pkg/vector"
)

// rrfConstant is the k parameter in Reciprocal Rank Fusion (RRF).
// A value of 60 is standard; higher values reduce the influence of rank position.
const rrfConstant = 60

// Search performs hybrid semantic + BM25 search over a collection using
// Reciprocal Rank Fusion (RRF) to combine both ranked lists.
//
// opts.Alpha controls the weighting of vector results (0 = pure BM25, 1 = pure
// vector). The default is 0.7 (70% vector, 30% BM25).
func (s *Store) Search(ctx context.Context, userID, collectionID, query string, opts types.SearchOptions) ([]*types.SearchResult, error) {
	if opts.K <= 0 {
		opts.K = 10
	}
	if opts.Alpha < 0 || opts.Alpha > 1 {
		opts.Alpha = 0.7
	}

	coll, err := s.getCollectionByID(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	perm, _ := s.GetPermission(ctx, userID, collectionID)
	if err := rbac.CanRead(userID, coll, perm); err != nil {
		return nil, err
	}

	// candidateK is the number of candidates we pull from each ranker before fusion.
	candidateK := opts.K * 5
	if candidateK < 50 {
		candidateK = 50
	}

	rrfScores := make(map[string]float64)
	vecScores := make(map[string]float64)
	bm25Scores := make(map[string]float64)

	s.mu.RLock()
	// --- Vector search ---
	if vecs, ok := s.vectors[collectionID]; ok && len(vecs) > 0 {
		queryVec, err := s.Embed(ctx, query)
		if err != nil {
			s.mu.RUnlock()
			return nil, fmt.Errorf("search: embed query: %w", err)
		}
		hits := vector.FlatSearch(vecs, queryVec, candidateK)
		for rank, hit := range hits {
			rrfScores[hit.ID] += opts.Alpha / float64(rank+rrfConstant)
			vecScores[hit.ID] = hit.Score
		}
	}

	// --- BM25 search ---
	if idx, ok := s.bm25idx[collectionID]; ok && idx.Len() > 0 {
		hits := idx.Search(query, candidateK)
		for rank, hit := range hits {
			rrfScores[hit.DocID] += (1 - opts.Alpha) / float64(rank+rrfConstant)
			bm25Scores[hit.DocID] = hit.Score
		}
	}
	s.mu.RUnlock()

	if len(rrfScores) == 0 {
		return nil, nil
	}

	// --- Sort by combined RRF score ---
	type scored struct {
		id    string
		score float64
	}
	ranked := make([]scored, 0, len(rrfScores))
	for id, score := range rrfScores {
		ranked = append(ranked, scored{id, score})
	}
	sort.Slice(ranked, func(i, j int) bool {
		return ranked[i].score > ranked[j].score
	})
	if opts.K < len(ranked) {
		ranked = ranked[:opts.K]
	}

	// --- Fetch and return results ---
	results := make([]*types.SearchResult, 0, len(ranked))
	for _, r := range ranked {
		doc, err := s.getDocumentByID(ctx, r.id)
		if err != nil {
			continue // tolerate stale index entries
		}
		doc.Embedding = nil // strip raw embedding from search results
		results = append(results, &types.SearchResult{
			Document:    doc,
			Score:       r.score,
			VectorScore: vecScores[r.id],
			BM25Score:   bm25Scores[r.id],
		})
	}
	return results, nil
}

// SearchAll searches across every collection visible to userID.
// Results from all collections are merged and re-ranked by score.
func (s *Store) SearchAll(ctx context.Context, userID, query string, opts types.SearchOptions) ([]*types.SearchResult, error) {
	colls, err := s.ListCollections(ctx, userID)
	if err != nil {
		return nil, err
	}
	perCollK := opts.K
	if perCollK < 5 {
		perCollK = 5
	}
	perCollOpts := opts
	perCollOpts.K = perCollK

	var all []*types.SearchResult
	for _, coll := range colls {
		res, err := s.Search(ctx, userID, coll.ID, query, perCollOpts)
		if err != nil {
			continue // skip collections we can't read
		}
		all = append(all, res...)
	}

	// Re-rank merged results.
	sort.Slice(all, func(i, j int) bool {
		return all[i].Score > all[j].Score
	})
	if opts.K < len(all) {
		all = all[:opts.K]
	}
	return all, nil
}
