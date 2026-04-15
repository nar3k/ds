package types

import "time"

// ContentType describes the kind of content stored in a document.
type ContentType string

const (
	ContentTypeText     ContentType = "text"
	ContentTypeMarkdown ContentType = "markdown"
	ContentTypeImage    ContentType = "image"
	ContentTypeSummary  ContentType = "summary"
)

// Visibility controls who can access a collection.
type Visibility string

const (
	VisibilityPersonal Visibility = "personal"
	VisibilityShared   Visibility = "shared"
)

// Role defines what a user can do on a shared collection.
type Role string

const (
	RoleOwner  Role = "owner"
	RoleEditor Role = "editor"
	RoleViewer Role = "viewer"
)

// User is a person or agent that interacts with the store.
type User struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	APIKeyHash string    `json:"api_key_hash"` // SHA-256 hex of API key
	CreatedAt  time.Time `json:"created_at"`
}

// Collection is a named group of documents with a visibility setting.
type Collection struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	OwnerID     string     `json:"owner_id"`
	Visibility  Visibility `json:"visibility"`
	CreatedAt   time.Time  `json:"created_at"`
}

// Document is a unit of stored content with an optional embedding.
type Document struct {
	ID           string                 `json:"id"`
	CollectionID string                 `json:"collection_id"`
	Content      string                 `json:"content"`
	ContentType  ContentType            `json:"content_type"`
	Embedding    []float32              `json:"embedding,omitempty"`
	Metadata     map[string]interface{} `json:"metadata,omitempty"`
	AuthorID     string                 `json:"author_id"`
	CreatedAt    time.Time              `json:"created_at"`
	UpdatedAt    time.Time              `json:"updated_at"`
}

// Permission grants a user a role on a shared collection.
type Permission struct {
	UserID       string    `json:"user_id"`
	CollectionID string    `json:"collection_id"`
	Role         Role      `json:"role"`
	GrantedAt    time.Time `json:"granted_at"`
}

// SearchResult holds a retrieved document with its relevance scores.
type SearchResult struct {
	Document    *Document `json:"document"`
	Score       float64   `json:"score"`        // combined RRF score
	VectorScore float64   `json:"vector_score"` // cosine similarity
	BM25Score   float64   `json:"bm25_score"`   // BM25 relevance
}

// SearchOptions controls hybrid search behaviour.
type SearchOptions struct {
	K     int     // number of results to return
	Alpha float64 // weight of vector score (0–1); BM25 weight = 1 − Alpha
}

// DefaultSearchOptions returns sensible defaults.
func DefaultSearchOptions() SearchOptions {
	return SearchOptions{K: 10, Alpha: 0.7}
}
