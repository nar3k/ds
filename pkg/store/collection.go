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

// permKey returns the bbolt key for a permission record.
func permKey(userID, collID string) []byte {
	return []byte(userID + "/" + collID)
}

// collDocKey returns the bbolt key for the collection→document index.
func collDocKey(collID, docID string) []byte {
	return []byte(collID + "/" + docID)
}

// CreateCollection creates a new collection owned by userID.
func (s *Store) CreateCollection(ctx context.Context, userID, name, description string, visibility types.Visibility) (*types.Collection, error) {
	coll := &types.Collection{
		ID:          uuid.New().String(),
		Name:        name,
		Description: description,
		OwnerID:     userID,
		Visibility:  visibility,
		CreatedAt:   time.Now().UTC(),
	}
	err := s.db.Update(func(tx *bolt.Tx) error {
		return putJSON(tx.Bucket(bucketCollections), []byte(coll.ID), coll)
	})
	if err != nil {
		return nil, fmt.Errorf("create collection: %w", err)
	}
	return coll, nil
}

// GetCollection returns a collection if userID is allowed to read it.
func (s *Store) GetCollection(ctx context.Context, userID, collectionID string) (*types.Collection, error) {
	coll, err := s.getCollectionByID(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	perm, _ := s.GetPermission(ctx, userID, collectionID)
	if err := rbac.CanRead(userID, coll, perm); err != nil {
		return nil, err
	}
	return coll, nil
}

// getCollectionByID fetches a collection without RBAC.
func (s *Store) getCollectionByID(ctx context.Context, collectionID string) (*types.Collection, error) {
	var coll types.Collection
	err := s.db.View(func(tx *bolt.Tx) error {
		return getJSON(tx.Bucket(bucketCollections), []byte(collectionID), &coll)
	})
	if err != nil {
		return nil, fmt.Errorf("collection %s: %w", collectionID, err)
	}
	return &coll, nil
}

// ListCollections returns all collections visible to userID.
// A collection is visible if the user is the owner, has an explicit permission,
// or the collection is shared.
func (s *Store) ListCollections(ctx context.Context, userID string) ([]*types.Collection, error) {
	var colls []*types.Collection
	err := s.db.View(func(tx *bolt.Tx) error {
		pb := tx.Bucket(bucketPermissions)
		return tx.Bucket(bucketCollections).ForEach(func(_, v []byte) error {
			var coll types.Collection
			if err := json.Unmarshal(v, &coll); err != nil {
				return err
			}
			// Check visibility: owner, shared, or explicit permission.
			if coll.OwnerID == userID || coll.Visibility == types.VisibilityShared {
				colls = append(colls, &coll)
				return nil
			}
			if pb.Get(permKey(userID, coll.ID)) != nil {
				colls = append(colls, &coll)
			}
			return nil
		})
	})
	if err != nil {
		return nil, fmt.Errorf("list collections: %w", err)
	}
	return colls, nil
}

// UpdateCollection updates the name, description, or visibility of a collection.
// Only owners or owner-role grantees may update.
func (s *Store) UpdateCollection(ctx context.Context, userID, collectionID, name, description string, visibility types.Visibility) (*types.Collection, error) {
	coll, err := s.getCollectionByID(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	perm, _ := s.GetPermission(ctx, userID, collectionID)
	if err := rbac.CanAdmin(userID, coll, perm); err != nil {
		return nil, err
	}
	if name != "" {
		coll.Name = name
	}
	if description != "" {
		coll.Description = description
	}
	if visibility != "" {
		coll.Visibility = visibility
	}
	err = s.db.Update(func(tx *bolt.Tx) error {
		return putJSON(tx.Bucket(bucketCollections), []byte(coll.ID), coll)
	})
	if err != nil {
		return nil, fmt.Errorf("update collection: %w", err)
	}
	return coll, nil
}

// DeleteCollection removes a collection and all its documents.
func (s *Store) DeleteCollection(ctx context.Context, userID, collectionID string) error {
	coll, err := s.getCollectionByID(ctx, collectionID)
	if err != nil {
		return err
	}
	perm, _ := s.GetPermission(ctx, userID, collectionID)
	if err := rbac.CanAdmin(userID, coll, perm); err != nil {
		return err
	}

	// Collect doc IDs for the collection.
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
		return fmt.Errorf("delete collection: list docs: %w", err)
	}

	return s.db.Update(func(tx *bolt.Tx) error {
		db := tx.Bucket(bucketDocuments)
		cdb := tx.Bucket(bucketCollDocs)
		for _, docID := range docIDs {
			_ = db.Delete([]byte(docID))
			_ = cdb.Delete(collDocKey(collectionID, docID))
		}
		// Remove in-memory indexes.
		s.mu.Lock()
		delete(s.bm25idx, collectionID)
		delete(s.vectors, collectionID)
		s.mu.Unlock()
		return tx.Bucket(bucketCollections).Delete([]byte(collectionID))
	})
}

// GrantAccess grants role to granteeID on collectionID.
// Only the collection owner or a user with owner role may grant.
func (s *Store) GrantAccess(ctx context.Context, granterID, granteeID, collectionID string, role types.Role) error {
	coll, err := s.getCollectionByID(ctx, collectionID)
	if err != nil {
		return err
	}
	perm, _ := s.GetPermission(ctx, granterID, collectionID)
	if err := rbac.CanAdmin(granterID, coll, perm); err != nil {
		return err
	}
	p := &types.Permission{
		UserID:       granteeID,
		CollectionID: collectionID,
		Role:         role,
		GrantedAt:    time.Now().UTC(),
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		return putJSON(tx.Bucket(bucketPermissions), permKey(granteeID, collectionID), p)
	})
}

// RevokeAccess removes granteeID's permission on collectionID.
func (s *Store) RevokeAccess(ctx context.Context, revokerID, granteeID, collectionID string) error {
	coll, err := s.getCollectionByID(ctx, collectionID)
	if err != nil {
		return err
	}
	perm, _ := s.GetPermission(ctx, revokerID, collectionID)
	if err := rbac.CanAdmin(revokerID, coll, perm); err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketPermissions).Delete(permKey(granteeID, collectionID))
	})
}

// GetPermission returns the explicit permission for userID on collectionID.
// Returns nil, nil when no explicit permission exists (not an error).
func (s *Store) GetPermission(ctx context.Context, userID, collectionID string) (*types.Permission, error) {
	var perm types.Permission
	err := s.db.View(func(tx *bolt.Tx) error {
		v := tx.Bucket(bucketPermissions).Get(permKey(userID, collectionID))
		if v == nil {
			return nil // no explicit permission is OK
		}
		return json.Unmarshal(v, &perm)
	})
	if err != nil {
		return nil, err
	}
	if perm.UserID == "" {
		return nil, nil
	}
	return &perm, nil
}

// ListPermissions returns all permissions on a collection.
func (s *Store) ListPermissions(ctx context.Context, userID, collectionID string) ([]*types.Permission, error) {
	coll, err := s.getCollectionByID(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	perm, _ := s.GetPermission(ctx, userID, collectionID)
	if err := rbac.CanAdmin(userID, coll, perm); err != nil {
		return nil, err
	}
	var perms []*types.Permission
	prefix := []byte(collectionID)
	err = s.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(bucketPermissions).Cursor()
		for k, v := c.First(); k != nil; k, v = c.Next() {
			// Key format: userID/collID — we want all where collID matches.
			var p types.Permission
			if err := json.Unmarshal(v, &p); err != nil {
				return err
			}
			if p.CollectionID == string(prefix) {
				perms = append(perms, &p)
			}
		}
		return nil
	})
	return perms, err
}
