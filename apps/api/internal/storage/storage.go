// Package storage is a thin wrapper over an S3-compatible object store
// (MinIO locally, S3 in prod). It is intentionally minimal — the broader
// object-storage lifecycle (retention, signed URLs, per-tenant prefixes as a
// first-class concept) is PRO-8's job; this exists so the Recall.ai recording
// pipeline (PRO-20) has somewhere to stream bytes.
package storage

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Config holds the S3/MinIO connection settings.
type Config struct {
	Endpoint  string // host:port, no scheme (e.g. "localhost:9000")
	AccessKey string
	SecretKey string
	Bucket    string
	Region    string
	UseSSL    bool
}

// Client wraps a minio.Client bound to one bucket.
type Client struct {
	mc     *minio.Client
	bucket string
}

// New constructs a Client and ensures the bucket exists.
func New(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.Endpoint == "" || cfg.Bucket == "" {
		return nil, fmt.Errorf("storage: Endpoint and Bucket are required")
	}
	mc, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
		Region: cfg.Region,
	})
	if err != nil {
		return nil, fmt.Errorf("storage: new client: %w", err)
	}

	exists, err := mc.BucketExists(ctx, cfg.Bucket)
	if err != nil {
		return nil, fmt.Errorf("storage: bucket check: %w", err)
	}
	if !exists {
		if err := mc.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{Region: cfg.Region}); err != nil {
			return nil, fmt.Errorf("storage: create bucket %q: %w", cfg.Bucket, err)
		}
	}

	return &Client{mc: mc, bucket: cfg.Bucket}, nil
}

// Put streams r into the bucket at key. size may be -1 when unknown (the
// client then buffers in chunks). Returns the stored object key.
func (c *Client) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) (string, error) {
	_, err := c.mc.PutObject(ctx, c.bucket, key, r, size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return "", fmt.Errorf("storage.Put %q: %w", key, err)
	}
	return key, nil
}

// Bucket returns the bucket name this client writes to.
func (c *Client) Bucket() string { return c.bucket }

// Get reads an object fully. Use for small files (attachments, statements).
func (c *Client) Get(ctx context.Context, key string) ([]byte, error) {
	obj, err := c.mc.GetObject(ctx, c.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("storage.Get: %w", err)
	}
	defer obj.Close()
	return io.ReadAll(obj)
}

// Delete removes an object.
func (c *Client) Delete(ctx context.Context, key string) error {
	return c.mc.RemoveObject(ctx, c.bucket, key, minio.RemoveObjectOptions{})
}

// PresignGet returns a time-limited download URL.
func (c *Client) PresignGet(ctx context.Context, key, fileName string, ttl time.Duration) (string, error) {
	params := url.Values{}
	if fileName != "" {
		params.Set("response-content-disposition", fmt.Sprintf("attachment; filename=%q", fileName))
	}
	u, err := c.mc.PresignedGetObject(ctx, c.bucket, key, ttl, params)
	if err != nil {
		return "", fmt.Errorf("storage.PresignGet: %w", err)
	}
	return u.String(), nil
}

// Object is a stored object as List reports it.
type Object struct {
	Key          string
	LastModified time.Time
}

// List returns every object whose key starts with prefix.
func (c *Client) List(ctx context.Context, prefix string) ([]Object, error) {
	ctx, cancel := context.WithCancel(ctx) // stops the listing goroutine on an early return
	defer cancel()
	var out []Object
	for o := range c.mc.ListObjects(ctx, c.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return nil, fmt.Errorf("storage.List: %w", o.Err)
		}
		out = append(out, Object{Key: o.Key, LastModified: o.LastModified})
	}
	return out, nil
}
