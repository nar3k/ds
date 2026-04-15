// ocdb is the command-line interface for the OpenClaw embedded vector database.
//
// Usage:
//
//	ocdb [command] [flags]
//
// Configuration:
//
//	OCDB_DB_PATH   Directory for the database file (default: ~/.ocdb/data)
//	OCDB_API_KEY   API key for authentication
//	OCDB_NEBIUS_KEY  Nebius AI API key for embeddings
//	OCDB_OLLAMA_URL  Ollama base URL (default: http://localhost:11434)
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/nar3k/ds/pkg/embed"
	ocdbsync "github.com/nar3k/ds/pkg/sync"
	"github.com/nar3k/ds/pkg/store"
	"github.com/nar3k/ds/pkg/types"
)

// Global flags.
var (
	dbPath string
	apiKey string
)

func main() {
	root := &cobra.Command{
		Use:   "ocdb",
		Short: "OpenClaw embedded vector database",
		Long: `ocdb is a local-first vector database for the OpenClaw AI assistant.
It stores documents, conversation history, and embeddings for hybrid semantic
and keyword search across personal and shared collections.`,
	}

	root.PersistentFlags().StringVar(&dbPath, "db-path", defaultDBPath(), "Database directory path")
	root.PersistentFlags().StringVar(&apiKey, "api-key", os.Getenv("OCDB_API_KEY"), "API key (or set OCDB_API_KEY)")

	root.AddCommand(
		newUserCmd(),
		newCollectionCmd(),
		newDocumentCmd(),
		newSearchCmd(),
		newSnapshotCmd(),
	)

	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}

func defaultDBPath() string {
	if v := os.Getenv("OCDB_DB_PATH"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".ocdb/data"
	}
	return filepath.Join(home, ".ocdb", "data")
}

// openStore opens the database with the configured embedding provider.
func openStore() (*store.Store, error) {
	embedder := embed.New(embed.Config{
		NebiusAPIKey:  os.Getenv("OCDB_NEBIUS_KEY"),
		NebiusBaseURL: os.Getenv("OCDB_NEBIUS_URL"),
		NebiusModel:   os.Getenv("OCDB_NEBIUS_MODEL"),
		OllamaBaseURL: envOrDefault("OCDB_OLLAMA_URL", "http://localhost:11434"),
		OllamaModel:   envOrDefault("OCDB_OLLAMA_MODEL", "nomic-embed-text"),
	})
	return store.Open(store.Config{
		Path:     dbPath,
		Embedder: embedder,
	})
}

// authenticate validates the current API key and returns the user.
func authenticate(s *store.Store) (*types.User, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("no API key provided; use --api-key or set OCDB_API_KEY")
	}
	return s.AuthenticateUser(context.Background(), apiKey)
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// printJSON prints v as indented JSON to stdout.
func printJSON(v interface{}) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// --- user commands -------------------------------------------------------

func newUserCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "user",
		Short: "Manage users",
	}
	cmd.AddCommand(newUserCreateCmd(), newUserListCmd())
	return cmd
}

func newUserCreateCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new user and print their API key",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, key, err := s.CreateUser(context.Background(), name)
			if err != nil {
				return err
			}
			fmt.Printf("User created:\n  ID:      %s\n  Name:    %s\n  API Key: %s\n\nStore this key — it will not be shown again.\n", user.ID, user.Name, key)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "User name (required)")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func newUserListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all users",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			if _, err := authenticate(s); err != nil {
				return err
			}
			users, err := s.ListUsers(context.Background())
			if err != nil {
				return err
			}
			printJSON(users)
			return nil
		},
	}
}

// --- collection commands -------------------------------------------------

func newCollectionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "collection",
		Short: "Manage collections",
	}
	cmd.AddCommand(
		newCollectionCreateCmd(),
		newCollectionListCmd(),
		newCollectionGrantCmd(),
		newCollectionRevokeCmd(),
		newCollectionDeleteCmd(),
	)
	return cmd
}

func newCollectionCreateCmd() *cobra.Command {
	var name, description, visibility string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new collection",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, err := authenticate(s)
			if err != nil {
				return err
			}
			vis := types.Visibility(visibility)
			if vis != types.VisibilityPersonal && vis != types.VisibilityShared {
				return fmt.Errorf("visibility must be 'personal' or 'shared'")
			}
			coll, err := s.CreateCollection(context.Background(), user.ID, name, description, vis)
			if err != nil {
				return err
			}
			printJSON(coll)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Collection name (required)")
	cmd.Flags().StringVar(&description, "desc", "", "Collection description")
	cmd.Flags().StringVar(&visibility, "visibility", "personal", "Visibility: personal or shared")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func newCollectionListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List collections accessible to the current user",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, err := authenticate(s)
			if err != nil {
				return err
			}
			colls, err := s.ListCollections(context.Background(), user.ID)
			if err != nil {
				return err
			}
			printJSON(colls)
			return nil
		},
	}
}

func newCollectionGrantCmd() *cobra.Command {
	var collID, granteeID, role string
	cmd := &cobra.Command{
		Use:   "grant",
		Short: "Grant a user access to a shared collection",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, err := authenticate(s)
			if err != nil {
				return err
			}
			r := types.Role(role)
			if r != types.RoleOwner && r != types.RoleEditor && r != types.RoleViewer {
				return fmt.Errorf("role must be owner, editor, or viewer")
			}
			if err := s.GrantAccess(context.Background(), user.ID, granteeID, collID, r); err != nil {
				return err
			}
			fmt.Printf("Granted %s access to %s for user %s\n", role, collID, granteeID)
			return nil
		},
	}
	cmd.Flags().StringVar(&collID, "collection", "", "Collection ID (required)")
	cmd.Flags().StringVar(&granteeID, "user", "", "User ID to grant access to (required)")
	cmd.Flags().StringVar(&role, "role", "viewer", "Role: owner, editor, or viewer")
	_ = cmd.MarkFlagRequired("collection")
	_ = cmd.MarkFlagRequired("user")
	return cmd
}

func newCollectionRevokeCmd() *cobra.Command {
	var collID, granteeID string
	cmd := &cobra.Command{
		Use:   "revoke",
		Short: "Revoke a user's access to a collection",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, err := authenticate(s)
			if err != nil {
				return err
			}
			if err := s.RevokeAccess(context.Background(), user.ID, granteeID, collID); err != nil {
				return err
			}
			fmt.Printf("Revoked access to %s for user %s\n", collID, granteeID)
			return nil
		},
	}
	cmd.Flags().StringVar(&collID, "collection", "", "Collection ID (required)")
	cmd.Flags().StringVar(&granteeID, "user", "", "User ID to revoke (required)")
	_ = cmd.MarkFlagRequired("collection")
	_ = cmd.MarkFlagRequired("user")
	return cmd
}

func newCollectionDeleteCmd() *cobra.Command {
	var collID string
	cmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete a collection and all its documents",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, err := authenticate(s)
			if err != nil {
				return err
			}
			if err := s.DeleteCollection(context.Background(), user.ID, collID); err != nil {
				return err
			}
			fmt.Printf("Deleted collection %s\n", collID)
			return nil
		},
	}
	cmd.Flags().StringVar(&collID, "collection", "", "Collection ID (required)")
	_ = cmd.MarkFlagRequired("collection")
	return cmd
}

// --- document commands ---------------------------------------------------

func newDocumentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "document",
		Short: "Manage documents",
	}
	cmd.AddCommand(
		newDocAddCmd(),
		newDocGetCmd(),
		newDocListCmd(),
		newDocDeleteCmd(),
		newDocSummaryCmd(),
	)
	return cmd
}

func newDocAddCmd() *cobra.Command {
	var collID, content, contentType, filePath string
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add a document to a collection",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, err := authenticate(s)
			if err != nil {
				return err
			}

			body := content
			if filePath != "" {
				data, err := os.ReadFile(filePath)
				if err != nil {
					return fmt.Errorf("read file: %w", err)
				}
				body = string(data)
				if contentType == "" && (filepath.Ext(filePath) == ".md" || filepath.Ext(filePath) == ".markdown") {
					contentType = string(types.ContentTypeMarkdown)
				}
			}
			if body == "" {
				return fmt.Errorf("provide --content or --file")
			}
			if contentType == "" {
				contentType = string(types.ContentTypeText)
			}

			doc := &types.Document{
				CollectionID: collID,
				Content:      body,
				ContentType:  types.ContentType(contentType),
			}
			result, err := s.AddDocument(context.Background(), user.ID, doc)
			if err != nil {
				return err
			}
			result.Embedding = nil // don't print raw vector
			printJSON(result)
			return nil
		},
	}
	cmd.Flags().StringVar(&collID, "collection", "", "Collection ID (required)")
	cmd.Flags().StringVar(&content, "content", "", "Document text content")
	cmd.Flags().StringVar(&filePath, "file", "", "Path to file to ingest")
	cmd.Flags().StringVar(&contentType, "type", "", "Content type: text, markdown, image, summary")
	_ = cmd.MarkFlagRequired("collection")
	return cmd
}

func newDocGetCmd() *cobra.Command {
	var docID string
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Get a document by ID",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, err := authenticate(s)
			if err != nil {
				return err
			}
			doc, err := s.GetDocument(context.Background(), user.ID, docID)
			if err != nil {
				return err
			}
			doc.Embedding = nil
			printJSON(doc)
			return nil
		},
	}
	cmd.Flags().StringVar(&docID, "id", "", "Document ID (required)")
	_ = cmd.MarkFlagRequired("id")
	return cmd
}

func newDocListCmd() *cobra.Command {
	var collID string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List documents in a collection",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, err := authenticate(s)
			if err != nil {
				return err
			}
			docs, err := s.ListDocuments(context.Background(), user.ID, collID)
			if err != nil {
				return err
			}
			printJSON(docs)
			return nil
		},
	}
	cmd.Flags().StringVar(&collID, "collection", "", "Collection ID (required)")
	_ = cmd.MarkFlagRequired("collection")
	return cmd
}

func newDocDeleteCmd() *cobra.Command {
	var docID string
	cmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete a document",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, err := authenticate(s)
			if err != nil {
				return err
			}
			if err := s.DeleteDocument(context.Background(), user.ID, docID); err != nil {
				return err
			}
			fmt.Printf("Deleted document %s\n", docID)
			return nil
		},
	}
	cmd.Flags().StringVar(&docID, "id", "", "Document ID (required)")
	_ = cmd.MarkFlagRequired("id")
	return cmd
}

func newDocSummaryCmd() *cobra.Command {
	var collID, sourceDocID, summary string
	cmd := &cobra.Command{
		Use:   "summarize",
		Short: "Store an AI-generated summary linked to a source document",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, err := authenticate(s)
			if err != nil {
				return err
			}
			doc, err := s.AddSummary(context.Background(), user.ID, collID, sourceDocID, summary)
			if err != nil {
				return err
			}
			doc.Embedding = nil
			printJSON(doc)
			return nil
		},
	}
	cmd.Flags().StringVar(&collID, "collection", "", "Collection ID (required)")
	cmd.Flags().StringVar(&sourceDocID, "source", "", "Source document ID")
	cmd.Flags().StringVar(&summary, "summary", "", "Summary text (required)")
	_ = cmd.MarkFlagRequired("collection")
	_ = cmd.MarkFlagRequired("summary")
	return cmd
}

// --- search commands -----------------------------------------------------

func newSearchCmd() *cobra.Command {
	var collID, query string
	var k int
	var alpha float64
	var all bool
	cmd := &cobra.Command{
		Use:   "search",
		Short: "Hybrid semantic + keyword search",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			user, err := authenticate(s)
			if err != nil {
				return err
			}

			opts := types.SearchOptions{K: k, Alpha: alpha}
			ctx := context.Background()

			var results []*types.SearchResult
			if all {
				results, err = s.SearchAll(ctx, user.ID, query, opts)
			} else {
				if collID == "" {
					return fmt.Errorf("provide --collection or --all")
				}
				results, err = s.Search(ctx, user.ID, collID, query, opts)
			}
			if err != nil {
				return err
			}
			printJSON(results)
			return nil
		},
	}
	cmd.Flags().StringVar(&collID, "collection", "", "Collection ID to search")
	cmd.Flags().StringVar(&query, "query", "", "Search query (required)")
	cmd.Flags().IntVar(&k, "k", 10, "Number of results")
	cmd.Flags().Float64Var(&alpha, "alpha", 0.7, "Vector weight 0–1 (BM25 weight = 1−alpha)")
	cmd.Flags().BoolVar(&all, "all", false, "Search across all visible collections")
	_ = cmd.MarkFlagRequired("query")
	return cmd
}

// --- snapshot commands ---------------------------------------------------

func newSnapshotCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "snapshot",
		Short: "Snapshot and sync the database",
	}
	cmd.AddCommand(newSnapshotCreateCmd(), newSnapshotSyncCmd(), newSnapshotRestoreCmd(), newSnapshotListCmd())
	return cmd
}

func newSnapshotCreateCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a local snapshot of the database",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			if _, err := authenticate(s); err != nil {
				return err
			}
			if output == "" {
				output = ocdbsync.TimestampedName()
			}
			if err := s.Snapshot(output); err != nil {
				return err
			}
			fmt.Printf("Snapshot written to %s\n", output)
			return nil
		},
	}
	cmd.Flags().StringVar(&output, "output", "", "Output file path (default: timestamped name)")
	return cmd
}

func newSnapshotSyncCmd() *cobra.Command {
	var bucket, prefix, endpoint, region, accessKey, secretKey, localPath string
	cmd := &cobra.Command{
		Use:   "push",
		Short: "Push a snapshot to S3-compatible object storage",
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := openStore()
			if err != nil {
				return err
			}
			defer s.Close()
			if _, err := authenticate(s); err != nil {
				return err
			}

			if localPath == "" {
				localPath = ocdbsync.TimestampedName()
				if err := s.Snapshot(localPath); err != nil {
					return err
				}
				defer os.Remove(localPath)
			}

			client, err := ocdbsync.NewClient(ocdbsync.S3Config{
				Endpoint:        endpoint,
				Region:          envOrDefault("AWS_REGION", region),
				Bucket:          bucket,
				Prefix:          prefix,
				AccessKeyID:     envOrDefault("AWS_ACCESS_KEY_ID", accessKey),
				SecretAccessKey: envOrDefault("AWS_SECRET_ACCESS_KEY", secretKey),
			})
			if err != nil {
				return err
			}

			name := filepath.Base(localPath)
			if err := client.Upload(context.Background(), localPath, name); err != nil {
				return err
			}
			fmt.Printf("Snapshot %s pushed to s3://%s/%s/%s\n", localPath, bucket, prefix, name)
			return nil
		},
	}
	cmd.Flags().StringVar(&bucket, "bucket", "", "S3 bucket name (required)")
	cmd.Flags().StringVar(&prefix, "prefix", "openclaw/snapshots", "S3 key prefix")
	cmd.Flags().StringVar(&endpoint, "endpoint", "", "S3 endpoint URL (for non-AWS providers)")
	cmd.Flags().StringVar(&region, "region", "us-east-1", "AWS region")
	cmd.Flags().StringVar(&accessKey, "access-key", "", "AWS access key ID")
	cmd.Flags().StringVar(&secretKey, "secret-key", "", "AWS secret access key")
	cmd.Flags().StringVar(&localPath, "file", "", "Local snapshot file (creates one if omitted)")
	_ = cmd.MarkFlagRequired("bucket")
	return cmd
}

func newSnapshotListCmd() *cobra.Command {
	var bucket, prefix, endpoint, region, accessKey, secretKey string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List snapshots in S3",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := ocdbsync.NewClient(ocdbsync.S3Config{
				Endpoint:        endpoint,
				Region:          envOrDefault("AWS_REGION", region),
				Bucket:          bucket,
				Prefix:          prefix,
				AccessKeyID:     envOrDefault("AWS_ACCESS_KEY_ID", accessKey),
				SecretAccessKey: envOrDefault("AWS_SECRET_ACCESS_KEY", secretKey),
			})
			if err != nil {
				return err
			}
			keys, err := client.ListSnapshots(context.Background())
			if err != nil {
				return err
			}
			for _, k := range keys {
				fmt.Println(k)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&bucket, "bucket", "", "S3 bucket name (required)")
	cmd.Flags().StringVar(&prefix, "prefix", "openclaw/snapshots", "S3 key prefix")
	cmd.Flags().StringVar(&endpoint, "endpoint", "", "S3 endpoint URL")
	cmd.Flags().StringVar(&region, "region", "us-east-1", "AWS region")
	cmd.Flags().StringVar(&accessKey, "access-key", "", "AWS access key ID")
	cmd.Flags().StringVar(&secretKey, "secret-key", "", "AWS secret access key")
	_ = cmd.MarkFlagRequired("bucket")
	return cmd
}

func newSnapshotRestoreCmd() *cobra.Command {
	var bucket, prefix, endpoint, region, accessKey, secretKey, snapshotKey, targetPath string
	cmd := &cobra.Command{
		Use:   "restore",
		Short: "Restore the database from an S3 snapshot",
		RunE: func(cmd *cobra.Command, args []string) error {
			if targetPath == "" {
				targetPath = filepath.Join(dbPath, "ocdb.bolt")
			}
			client, err := ocdbsync.NewClient(ocdbsync.S3Config{
				Endpoint:        endpoint,
				Region:          envOrDefault("AWS_REGION", region),
				Bucket:          bucket,
				Prefix:          prefix,
				AccessKeyID:     envOrDefault("AWS_ACCESS_KEY_ID", accessKey),
				SecretAccessKey: envOrDefault("AWS_SECRET_ACCESS_KEY", secretKey),
			})
			if err != nil {
				return err
			}
			if err := client.Download(context.Background(), snapshotKey, targetPath); err != nil {
				return err
			}
			fmt.Printf("Restored snapshot %s to %s\n", snapshotKey, targetPath)
			return nil
		},
	}
	cmd.Flags().StringVar(&bucket, "bucket", "", "S3 bucket name (required)")
	cmd.Flags().StringVar(&prefix, "prefix", "openclaw/snapshots", "S3 key prefix")
	cmd.Flags().StringVar(&snapshotKey, "key", "", "S3 object key to restore (required)")
	cmd.Flags().StringVar(&targetPath, "target", "", "Local path for restored file")
	cmd.Flags().StringVar(&endpoint, "endpoint", "", "S3 endpoint URL")
	cmd.Flags().StringVar(&region, "region", "us-east-1", "AWS region")
	cmd.Flags().StringVar(&accessKey, "access-key", "", "AWS access key ID")
	cmd.Flags().StringVar(&secretKey, "secret-key", "", "AWS secret access key")
	_ = cmd.MarkFlagRequired("bucket")
	_ = cmd.MarkFlagRequired("key")
	return cmd
}
