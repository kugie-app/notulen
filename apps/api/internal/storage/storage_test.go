package storage_test

import (
	"bytes"
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/kugie-app/notulen/apps/api/internal/storage"
)

// TestPut_roundTrip needs the local MinIO from docker-compose. It skips when
// nothing is listening on :9000.
func TestPut_roundTrip(t *testing.T) {
	const endpoint = "localhost:9000"
	conn, err := net.DialTimeout("tcp", endpoint, 300*time.Millisecond)
	if err != nil {
		t.Skipf("MinIO not reachable on %s — skipping (run docker compose up -d)", endpoint)
	}
	_ = conn.Close()

	ctx := context.Background()
	bucket := "notulen-storage-test"

	c, err := storage.New(ctx, storage.Config{
		Endpoint:  endpoint,
		AccessKey: "minioadmin",
		SecretKey: "minioadmin",
		Bucket:    bucket,
		Region:    "us-east-1",
	})
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}

	payload := []byte("hello recording bytes")
	key := "t1/m1/recording.bin"
	if _, err := c.Put(ctx, key, bytes.NewReader(payload), int64(len(payload)), "application/octet-stream"); err != nil {
		t.Fatalf("Put: %v", err)
	}

	// Read it back with a raw client to confirm it landed.
	raw, err := minio.New(endpoint, &minio.Options{
		Creds: credentials.NewStaticV4("minioadmin", "minioadmin", ""),
	})
	if err != nil {
		t.Fatalf("raw client: %v", err)
	}
	obj, err := raw.GetObject(ctx, bucket, key, minio.GetObjectOptions{})
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}
	defer obj.Close()
	got, _ := io.ReadAll(obj)
	if !bytes.Equal(got, payload) {
		t.Errorf("round trip: got %q, want %q", got, payload)
	}

	_ = raw.RemoveObject(ctx, bucket, key, minio.RemoveObjectOptions{})
}
