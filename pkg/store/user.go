package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	bolt "go.etcd.io/bbolt"

	"github.com/nar3k/ds/pkg/types"
)

// CreateUser creates a new user and returns the plaintext API key.
// The key is a random 32-byte value encoded as 64 hex characters.
// The key hash (SHA-256) is stored for O(1) lookup; the full hash is the
// canonical credential — store the returned key securely.
func (s *Store) CreateUser(ctx context.Context, name string) (*types.User, string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, "", fmt.Errorf("create user: generate key: %w", err)
	}
	apiKey := hex.EncodeToString(raw)

	h := sha256.Sum256([]byte(apiKey))
	keyHash := hex.EncodeToString(h[:])

	user := &types.User{
		ID:         uuid.New().String(),
		Name:       name,
		APIKeyHash: keyHash,
		CreatedAt:  time.Now().UTC(),
	}

	err := s.db.Update(func(tx *bolt.Tx) error {
		if err := putJSON(tx.Bucket(bucketUsers), []byte(user.ID), user); err != nil {
			return err
		}
		return tx.Bucket(bucketAPIKeys).Put([]byte(keyHash), []byte(user.ID))
	})
	if err != nil {
		return nil, "", fmt.Errorf("create user: %w", err)
	}
	return user, apiKey, nil
}

// AuthenticateUser validates an API key and returns the associated user.
// Returns an error if the key is invalid or does not exist.
func (s *Store) AuthenticateUser(ctx context.Context, apiKey string) (*types.User, error) {
	if len(apiKey) == 0 {
		return nil, fmt.Errorf("authenticate: empty api key")
	}
	h := sha256.Sum256([]byte(apiKey))
	keyHash := hex.EncodeToString(h[:])

	var userID string
	err := s.db.View(func(tx *bolt.Tx) error {
		v := tx.Bucket(bucketAPIKeys).Get([]byte(keyHash))
		if v == nil {
			return fmt.Errorf("authenticate: invalid api key")
		}
		userID = string(v)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetUserByID(ctx, userID)
}

// GetUserByID returns the user with the given ID.
func (s *Store) GetUserByID(ctx context.Context, userID string) (*types.User, error) {
	var user types.User
	err := s.db.View(func(tx *bolt.Tx) error {
		return getJSON(tx.Bucket(bucketUsers), []byte(userID), &user)
	})
	if err != nil {
		return nil, fmt.Errorf("get user %s: %w", userID, err)
	}
	return &user, nil
}

// ListUsers returns all users without exposing API key hashes.
func (s *Store) ListUsers(ctx context.Context) ([]*types.User, error) {
	var users []*types.User
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketUsers).ForEach(func(_, v []byte) error {
			var u types.User
			if err := json.Unmarshal(v, &u); err != nil {
				return err
			}
			u.APIKeyHash = "" // never expose
			users = append(users, &u)
			return nil
		})
	})
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return users, nil
}

// DeleteUser removes a user and their API key index entry.
func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		var u types.User
		if err := getJSON(tx.Bucket(bucketUsers), []byte(userID), &u); err != nil {
			return err
		}
		if err := tx.Bucket(bucketAPIKeys).Delete([]byte(u.APIKeyHash)); err != nil {
			return err
		}
		return tx.Bucket(bucketUsers).Delete([]byte(userID))
	})
}
