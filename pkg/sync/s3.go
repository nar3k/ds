// Package sync handles snapshotting the database to S3-compatible object storage.
package sync

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// S3Config holds the S3-compatible storage configuration.
type S3Config struct {
	Endpoint        string // e.g. https://storage.yandexcloud.net or https://s3.amazonaws.com
	Region          string
	Bucket          string
	Prefix          string // key prefix, e.g. "openclaw/snapshots"
	AccessKeyID     string
	SecretAccessKey string
}

// Client wraps the AWS S3 SDK for snapshot upload and download.
type Client struct {
	cfg    S3Config
	client *s3.Client
}

// NewClient creates an S3 sync client.
func NewClient(cfg S3Config) (*Client, error) {
	awsCfg, err := config.LoadDefaultConfig(context.Background(),
		config.WithRegion(cfg.Region),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			cfg.AccessKeyID, cfg.SecretAccessKey, "",
		)),
	)
	if err != nil {
		return nil, fmt.Errorf("s3 client: load config: %w", err)
	}

	var opts []func(*s3.Options)
	if cfg.Endpoint != "" {
		opts = append(opts, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
			o.UsePathStyle = true
		})
	}

	return &Client{
		cfg:    cfg,
		client: s3.NewFromConfig(awsCfg, opts...),
	}, nil
}

// snapshotKey returns the S3 key for a snapshot file.
func (c *Client) snapshotKey(name string) string {
	prefix := c.cfg.Prefix
	if prefix == "" {
		return name
	}
	return prefix + "/" + name
}

// Upload uploads a local file to S3.
// snapshotName is used as the object key suffix (e.g. "2024-01-15T12:00:00Z.bolt").
func (c *Client) Upload(ctx context.Context, localPath, snapshotName string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("s3 upload: open %s: %w", localPath, err)
	}
	defer f.Close()

	key := c.snapshotKey(snapshotName)
	_, err = c.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
		Body:   f,
	})
	if err != nil {
		return fmt.Errorf("s3 upload: put %s: %w", key, err)
	}
	return nil
}

// Download downloads an S3 object to a local file.
func (c *Client) Download(ctx context.Context, snapshotName, localPath string) error {
	key := c.snapshotKey(snapshotName)
	out, err := c.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("s3 download: get %s: %w", key, err)
	}
	defer out.Body.Close()

	if err := os.MkdirAll(filepath.Dir(localPath), 0o700); err != nil {
		return fmt.Errorf("s3 download: mkdir: %w", err)
	}
	f, err := os.Create(localPath)
	if err != nil {
		return fmt.Errorf("s3 download: create %s: %w", localPath, err)
	}
	defer f.Close()

	if _, err := io.Copy(f, out.Body); err != nil {
		return fmt.Errorf("s3 download: write: %w", err)
	}
	return nil
}

// ListSnapshots returns the available snapshot keys in S3.
func (c *Client) ListSnapshots(ctx context.Context) ([]string, error) {
	prefix := c.cfg.Prefix
	if prefix != "" {
		prefix += "/"
	}
	out, err := c.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(c.cfg.Bucket),
		Prefix: aws.String(prefix),
	})
	if err != nil {
		return nil, fmt.Errorf("s3 list snapshots: %w", err)
	}
	var keys []string
	for _, obj := range out.Contents {
		if obj.Key != nil {
			keys = append(keys, *obj.Key)
		}
	}
	return keys, nil
}

// TimestampedName returns a snapshot filename based on the current UTC time.
func TimestampedName() string {
	return fmt.Sprintf("ocdb-%s.bolt", time.Now().UTC().Format("20060102-150405"))
}
