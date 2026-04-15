// Package store is the embedded vector database for OpenClaw.
// It persists documents, embeddings, and indexes to a local BBolt file and
// supports hybrid semantic + keyword search across personal and shared
// collections with simple role-based access control.
package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	bolt "go.etcd.io/bbolt"

	"github.com/nar3k/ds/pkg/bm25"
	"github.com/nar3k/ds/pkg/embed"
	"github.com/nar3k/ds/pkg/types"
)

// BBolt bucket names.
var (
	bucketUsers       = []byte("users")
	bucketAPIKeys     = []byte("apikeys")   // sha256hex(key) → userID
	bucketCollections = []byte("collections")
	bucketDocuments   = []byte("documents")
	bucketCollDocs    = []byte("coll_docs") // collID/docID → docID
	bucketPermissions = []byte("permissions") // userID/collID → Permission
)

// Store is the main embedded vector database.
// It owns the BBolt file, in-memory BM25 indexes, and vector caches per collection.
type Store struct {
	db      *bolt.DB
	embedder embed.Provider
	path    string

	mu      sync.RWMutex
	bm25idx map[string]*bm25.Index            // collectionID → BM25 index
	vectors map[string]map[string][]float32   // collectionID → docID → embedding
}

// Config holds store configuration.
type Config struct {
	// Path is the directory that will contain the BBolt database file.
	Path string
	// Embedder is the embedding provider. May be nil to disable auto-embedding.
	Embedder embed.Provider
}

// Open opens or creates a Store at cfg.Path.
func Open(cfg Config) (*Store, error) {
	if err := os.MkdirAll(cfg.Path, 0o700); err != nil {
		return nil, fmt.Errorf("ocdb open: create dir: %w", err)
	}
	dbPath := filepath.Join(cfg.Path, "ocdb.bolt")
	db, err := bolt.Open(dbPath, 0o600, nil)
	if err != nil {
		return nil, fmt.Errorf("ocdb open: bolt: %w", err)
	}

	if err := initBuckets(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ocdb open: init buckets: %w", err)
	}

	s := &Store{
		db:       db,
		embedder: cfg.Embedder,
		path:     cfg.Path,
		bm25idx:  make(map[string]*bm25.Index),
		vectors:  make(map[string]map[string][]float32),
	}

	if err := s.loadIndexes(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ocdb open: load indexes: %w", err)
	}
	return s, nil
}

func initBuckets(db *bolt.DB) error {
	return db.Update(func(tx *bolt.Tx) error {
		for _, name := range [][]byte{
			bucketUsers, bucketAPIKeys, bucketCollections,
			bucketDocuments, bucketCollDocs, bucketPermissions,
		} {
			if _, err := tx.CreateBucketIfNotExists(name); err != nil {
				return err
			}
		}
		return nil
	})
}

// loadIndexes populates the in-memory BM25 and vector caches from disk.
func (s *Store) loadIndexes() error {
	return s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketDocuments).ForEach(func(_, v []byte) error {
			var doc types.Document
			if err := json.Unmarshal(v, &doc); err != nil {
				return err
			}
			s.indexDocInMemory(&doc)
			return nil
		})
	})
}

// indexDocInMemory adds a document to the in-memory BM25 and vector caches.
// Must be called with s.mu held for writing (or before the store is shared).
func (s *Store) indexDocInMemory(doc *types.Document) {
	cid := doc.CollectionID

	if _, ok := s.bm25idx[cid]; !ok {
		s.bm25idx[cid] = bm25.NewIndex()
	}
	s.bm25idx[cid].Add(doc.ID, doc.Content)

	if len(doc.Embedding) > 0 {
		if _, ok := s.vectors[cid]; !ok {
			s.vectors[cid] = make(map[string][]float32)
		}
		s.vectors[cid][doc.ID] = doc.Embedding
	}
}

// removeDocFromMemory removes a document from the in-memory caches.
// Must be called with s.mu held for writing.
func (s *Store) removeDocFromMemory(doc *types.Document) {
	cid := doc.CollectionID
	if idx, ok := s.bm25idx[cid]; ok {
		idx.Remove(doc.ID)
	}
	if vecs, ok := s.vectors[cid]; ok {
		delete(vecs, doc.ID)
	}
}

// Embed returns the embedding vector for text using the configured provider.
func (s *Store) Embed(ctx context.Context, text string) ([]float32, error) {
	if s.embedder == nil {
		return nil, fmt.Errorf("no embedding provider configured")
	}
	return s.embedder.Embed(ctx, text)
}

// DBPath returns the path to the underlying BBolt file.
func (s *Store) DBPath() string { return filepath.Join(s.path, "ocdb.bolt") }

// Close closes the store and releases the BBolt file lock.
func (s *Store) Close() error { return s.db.Close() }

// --- JSON helpers (package-internal) ------------------------------------

func marshal(v interface{}) ([]byte, error) { return json.Marshal(v) }

func putJSON(b *bolt.Bucket, key []byte, v interface{}) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return b.Put(key, data)
}

func getJSON(b *bolt.Bucket, key []byte, dst interface{}) error {
	v := b.Get(key)
	if v == nil {
		return fmt.Errorf("not found: %s", string(key))
	}
	return json.Unmarshal(v, dst)
}

// Snapshot writes a consistent copy of the BBolt file to outputPath.
func (s *Store) Snapshot(outputPath string) error {
	return s.db.View(func(tx *bolt.Tx) error {
		return tx.CopyFile(outputPath, 0o600)
	})
}

