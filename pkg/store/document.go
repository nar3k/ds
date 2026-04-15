package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	bolt "go.etcd.io/bbolt"

	"github.com/nar3k/ds/pkg/rbac"
	"github.com/nar3k/ds/pkg/types"
)

// AddDocument adds a document to a collection.
// If doc.Embedding is nil and an embedding provider is configured,
// the embedding is computed automatically from doc.Content.
func (s *Store) AddDocument(ctx context.Context, userID string, doc *types.Document) (*types.Document, error) {
	coll, err := s.getCollectionByID(ctx, doc.CollectionID)
	if err != nil {
		return nil, err
	}
	perm, _ := s.GetPermission(ctx, userID, doc.CollectionID)
	if err := rbac.CanWrite(userID, coll, perm); err != nil {
		return nil, err
	}

	// Auto-embed if no embedding provided.
	if len(doc.Embedding) == 0 && s.embedder != nil && doc.Content != "" {
		vec, err := s.embedder.Embed(ctx, doc.Content)
		if err != nil {
			return nil, fmt.Errorf("add document: embed: %w", err)
		}
		doc.Embedding = vec
	}

	now := time.Now().UTC()
	if doc.ID == "" {
		doc.ID = uuid.New().String()
	}
	if doc.AuthorID == "" {
		doc.AuthorID = userID
	}
	doc.CreatedAt = now
	doc.UpdatedAt = now
	if doc.ContentType == "" {
		doc.ContentType = types.ContentTypeText
	}

	err = s.db.Update(func(tx *bolt.Tx) error {
		if err := putJSON(tx.Bucket(bucketDocuments), []byte(doc.ID), doc); err != nil {
			return err
		}
		return tx.Bucket(bucketCollDocs).Put(collDocKey(doc.CollectionID, doc.ID), []byte(doc.ID))
	})
	if err != nil {
		return nil, fmt.Errorf("add document: %w", err)
	}

	s.mu.Lock()
	s.indexDocInMemory(doc)
	s.mu.Unlock()

	return doc, nil
}

// GetDocument returns a document by ID if userID may read its collection.
func (s *Store) GetDocument(ctx context.Context, userID, docID string) (*types.Document, error) {
	doc, err := s.getDocumentByID(ctx, docID)
	if err != nil {
		return nil, err
	}
	coll, err := s.getCollectionByID(ctx, doc.CollectionID)
	if err != nil {
		return nil, err
	}
	perm, _ := s.GetPermission(ctx, userID, doc.CollectionID)
	if err := rbac.CanRead(userID, coll, perm); err != nil {
		return nil, err
	}
	return doc, nil
}

// getDocumentByID fetches a document without RBAC checks.
func (s *Store) getDocumentByID(ctx context.Context, docID string) (*types.Document, error) {
	var doc types.Document
	err := s.db.View(func(tx *bolt.Tx) error {
		return getJSON(tx.Bucket(bucketDocuments), []byte(docID), &doc)
	})
	if err != nil {
		return nil, fmt.Errorf("document %s: %w", docID, err)
	}
	return &doc, nil
}

// ListDocuments returns all documents in a collection visible to userID.
func (s *Store) ListDocuments(ctx context.Context, userID, collectionID string) ([]*types.Document, error) {
	coll, err := s.getCollectionByID(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	perm, _ := s.GetPermission(ctx, userID, collectionID)
	if err := rbac.CanRead(userID, coll, perm); err != nil {
		return nil, err
	}

	var docIDs []string
	prefix := []byte(collectionID + "/")
	err = s.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(bucketCollDocs).Cursor()
		for k, v := c.Seek(prefix); k != nil && len(k) > len(prefix) && string(k[:len(prefix)]) == string(prefix); k, v = c.Next() {
			docIDs = append(docIDs, string(v))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list documents: %w", err)
	}

	docs := make([]*types.Document, 0, len(docIDs))
	err = s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketDocuments)
		for _, id := range docIDs {
			var doc types.Document
			if err := getJSON(b, []byte(id), &doc); err != nil {
				return err
			}
			doc.Embedding = nil // strip embeddings from list response
			docs = append(docs, &doc)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list documents: fetch: %w", err)
	}
	return docs, nil
}

// UpdateDocument replaces the content (and optionally re-embeds) a document.
func (s *Store) UpdateDocument(ctx context.Context, userID, docID, content string, metadata map[string]interface{}) (*types.Document, error) {
	doc, err := s.getDocumentByID(ctx, docID)
	if err != nil {
		return nil, err
	}
	coll, err := s.getCollectionByID(ctx, doc.CollectionID)
	if err != nil {
		return nil, err
	}
	perm, _ := s.GetPermission(ctx, userID, doc.CollectionID)
	if err := rbac.CanWrite(userID, coll, perm); err != nil {
		return nil, err
	}

	if content != "" {
		doc.Content = content
		// Re-embed on content change.
		if s.embedder != nil {
			vec, err := s.embedder.Embed(ctx, content)
			if err != nil {
				return nil, fmt.Errorf("update document: embed: %w", err)
			}
			doc.Embedding = vec
		}
	}
	if metadata != nil {
		doc.Metadata = metadata
	}
	doc.UpdatedAt = time.Now().UTC()

	err = s.db.Update(func(tx *bolt.Tx) error {
		return putJSON(tx.Bucket(bucketDocuments), []byte(doc.ID), doc)
	})
	if err != nil {
		return nil, fmt.Errorf("update document: %w", err)
	}

	s.mu.Lock()
	s.removeDocFromMemory(doc)
	s.indexDocInMemory(doc)
	s.mu.Unlock()

	return doc, nil
}

// DeleteDocument removes a document from its collection.
func (s *Store) DeleteDocument(ctx context.Context, userID, docID string) error {
	doc, err := s.getDocumentByID(ctx, docID)
	if err != nil {
		return err
	}
	coll, err := s.getCollectionByID(ctx, doc.CollectionID)
	if err != nil {
		return err
	}
	perm, _ := s.GetPermission(ctx, userID, doc.CollectionID)
	if err := rbac.CanWrite(userID, coll, perm); err != nil {
		return err
	}

	err = s.db.Update(func(tx *bolt.Tx) error {
		if err := tx.Bucket(bucketDocuments).Delete([]byte(docID)); err != nil {
			return err
		}
		return tx.Bucket(bucketCollDocs).Delete(collDocKey(doc.CollectionID, docID))
	})
	if err != nil {
		return fmt.Errorf("delete document: %w", err)
	}

	s.mu.Lock()
	s.removeDocFromMemory(doc)
	s.mu.Unlock()

	return nil
}

// AddSummary adds an AI-generated summary alongside a raw document.
// It stores the summary as a separate document with ContentTypeSummary
// and records the source document ID in metadata.
func (s *Store) AddSummary(ctx context.Context, userID, collectionID, sourceDocID, summary string) (*types.Document, error) {
	doc := &types.Document{
		CollectionID: collectionID,
		Content:      summary,
		ContentType:  types.ContentTypeSummary,
		Metadata: map[string]interface{}{
			"source_doc_id": sourceDocID,
		},
	}
	return s.AddDocument(ctx, userID, doc)
}

// BulkAdd adds multiple documents in a single transaction.
// Each document is auto-embedded if possible.
// Returns the IDs of successfully added documents.
func (s *Store) BulkAdd(ctx context.Context, userID string, docs []*types.Document) ([]string, error) {
	if len(docs) == 0 {
		return nil, nil
	}
	// Validate access once using the first document's collection.
	collectionID := docs[0].CollectionID
	coll, err := s.getCollectionByID(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	perm, _ := s.GetPermission(ctx, userID, collectionID)
	if err := rbac.CanWrite(userID, coll, perm); err != nil {
		return nil, err
	}

	// Compute embeddings outside the transaction.
	now := time.Now().UTC()
	for _, doc := range docs {
		if doc.CollectionID != collectionID {
			return nil, fmt.Errorf("bulk add: all documents must belong to the same collection")
		}
		if doc.ID == "" {
			doc.ID = uuid.New().String()
		}
		if doc.AuthorID == "" {
			doc.AuthorID = userID
		}
		doc.CreatedAt = now
		doc.UpdatedAt = now
		if doc.ContentType == "" {
			doc.ContentType = types.ContentTypeText
		}
		if len(doc.Embedding) == 0 && s.embedder != nil && doc.Content != "" {
			vec, err := s.embedder.Embed(ctx, doc.Content)
			if err != nil {
				return nil, fmt.Errorf("bulk add: embed %s: %w", doc.ID, err)
			}
			doc.Embedding = vec
		}
	}

	var ids []string
	err = s.db.Update(func(tx *bolt.Tx) error {
		db := tx.Bucket(bucketDocuments)
		cdb := tx.Bucket(bucketCollDocs)
		for _, doc := range docs {
			data, err := json.Marshal(doc)
			if err != nil {
				return err
			}
			if err := db.Put([]byte(doc.ID), data); err != nil {
				return err
			}
			if err := cdb.Put(collDocKey(doc.CollectionID, doc.ID), []byte(doc.ID)); err != nil {
				return err
			}
			ids = append(ids, doc.ID)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("bulk add: write: %w", err)
	}

	s.mu.Lock()
	for _, doc := range docs {
		s.indexDocInMemory(doc)
	}
	s.mu.Unlock()

	return ids, nil
}
