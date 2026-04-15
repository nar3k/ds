// Package bm25 provides an in-memory BM25 full-text index.
package bm25

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

// Okapi BM25 tuning parameters.
const (
	k1 = 1.5  // term frequency saturation
	b  = 0.75 // length normalisation
)

// Hit is a BM25 search result.
type Hit struct {
	DocID string
	Score float64
}

// Index is a thread-unsafe in-memory BM25 index.
// Callers are responsible for external synchronisation.
type Index struct {
	tf    map[string]map[string]int // tf[docID][term] = count
	df    map[string]int            // df[term] = number of docs containing it
	dl    map[string]int            // dl[docID] = token count
	avgdl float64
	n     int // total document count
}

// NewIndex creates an empty BM25 index.
func NewIndex() *Index {
	return &Index{
		tf: make(map[string]map[string]int),
		df: make(map[string]int),
		dl: make(map[string]int),
	}
}

// tokenize lowercases and splits text on non-alphanumeric characters.
func tokenize(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Add indexes a document. If docID already exists it is replaced.
func (idx *Index) Add(docID, text string) {
	if _, exists := idx.tf[docID]; exists {
		idx.Remove(docID)
	}
	tokens := tokenize(text)
	freq := make(map[string]int, len(tokens))
	for _, t := range tokens {
		freq[t]++
	}
	idx.tf[docID] = freq
	idx.dl[docID] = len(tokens)
	for term := range freq {
		idx.df[term]++
	}
	idx.n++
	idx.recomputeAvgdl()
}

// Remove removes a document from the index.
func (idx *Index) Remove(docID string) {
	freq, exists := idx.tf[docID]
	if !exists {
		return
	}
	for term := range freq {
		idx.df[term]--
		if idx.df[term] == 0 {
			delete(idx.df, term)
		}
	}
	delete(idx.tf, docID)
	delete(idx.dl, docID)
	idx.n--
	idx.recomputeAvgdl()
}

func (idx *Index) recomputeAvgdl() {
	if idx.n == 0 {
		idx.avgdl = 0
		return
	}
	total := 0
	for _, l := range idx.dl {
		total += l
	}
	idx.avgdl = float64(total) / float64(idx.n)
}

// Search returns up to k documents ranked by BM25 score for the query.
func (idx *Index) Search(query string, k int) []Hit {
	if idx.n == 0 {
		return nil
	}
	tokens := tokenize(query)
	scores := make(map[string]float64)
	for _, term := range tokens {
		df := float64(idx.df[term])
		if df == 0 {
			continue
		}
		idf := math.Log((float64(idx.n)-df+0.5)/(df+0.5) + 1)
		for docID, freq := range idx.tf {
			tf := float64(freq[term])
			if tf == 0 {
				continue
			}
			dl := float64(idx.dl[docID])
			norm := k1 * (1 - b + b*dl/idx.avgdl)
			scores[docID] += idf * (tf * (k1 + 1)) / (tf + norm)
		}
	}
	hits := make([]Hit, 0, len(scores))
	for id, score := range scores {
		hits = append(hits, Hit{DocID: id, Score: score})
	}
	sort.Slice(hits, func(i, j int) bool {
		return hits[i].Score > hits[j].Score
	})
	if k > len(hits) {
		k = len(hits)
	}
	return hits[:k]
}

// Len returns the number of indexed documents.
func (idx *Index) Len() int { return idx.n }
