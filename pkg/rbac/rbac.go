// Package rbac provides role-based access control checks for collections.
package rbac

import (
	"errors"

	"github.com/nar3k/ds/pkg/types"
)

// Sentinel errors returned by RBAC checks.
var (
	ErrForbidden = errors.New("permission denied")
	ErrNotFound  = errors.New("not found")
)

// CanRead returns nil if userID may read documents in the collection.
// Access is granted if the user is the owner, has any explicit permission,
// or the collection is shared (public read).
func CanRead(userID string, coll *types.Collection, perm *types.Permission) error {
	if coll.OwnerID == userID {
		return nil
	}
	if perm != nil {
		return nil
	}
	if coll.Visibility == types.VisibilityShared {
		return nil
	}
	return ErrForbidden
}

// CanWrite returns nil if userID may add or modify documents in the collection.
func CanWrite(userID string, coll *types.Collection, perm *types.Permission) error {
	if coll.OwnerID == userID {
		return nil
	}
	if perm != nil && (perm.Role == types.RoleOwner || perm.Role == types.RoleEditor) {
		return nil
	}
	return ErrForbidden
}

// CanAdmin returns nil if userID may grant/revoke permissions or delete the collection.
func CanAdmin(userID string, coll *types.Collection, perm *types.Permission) error {
	if coll.OwnerID == userID {
		return nil
	}
	if perm != nil && perm.Role == types.RoleOwner {
		return nil
	}
	return ErrForbidden
}

// EffectiveRole returns the role userID has on the collection, or "" for none.
func EffectiveRole(userID string, coll *types.Collection, perm *types.Permission) types.Role {
	if coll.OwnerID == userID {
		return types.RoleOwner
	}
	if perm != nil {
		return perm.Role
	}
	if coll.Visibility == types.VisibilityShared {
		return types.RoleViewer
	}
	return ""
}
