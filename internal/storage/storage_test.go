package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func TestParseConnectionString(t *testing.T) {
	cfg, err := ParseConnectionString("Type=Filesystem;Path=/var/lib/joplin;Mode=ReadAndWrite")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Type != "Filesystem" || cfg.Path != "/var/lib/joplin" {
		t.Fatalf("cfg = %+v", cfg)
	}

	cfg, err = ParseConnectionString("Type=S3;Bucket=my-bucket;Region=auto;AccessKeyId=ak;SecretAccessKeyId=sk;Endpoint=https://r2.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Type != "S3" || cfg.Bucket != "my-bucket" || cfg.Endpoint != "https://r2.example.com" || cfg.AccessKeyID != "ak" {
		t.Fatalf("cfg = %+v", cfg)
	}

	cfg, err = ParseConnectionString("")
	if err != nil || cfg.Type != "Database" {
		t.Fatalf("empty cfg = %+v err=%v", cfg, err)
	}

	for _, bad := range []string{
		"Type=Foo",
		"Type=Filesystem;BadKey=x",
		"Path=/tmp",
		"TypeFilesystem",
	} {
		if _, err := ParseConnectionString(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
	if _, err := Load("Type=Filesystem"); err == nil {
		t.Fatal("expected error for filesystem without path")
	}
	drv, err := Load("")
	if err != nil || drv != nil {
		t.Fatalf("database driver = %v %v", drv, err)
	}
}

func TestFSCrud(t *testing.T) {
	root := t.TempDir()
	drv, err := Load("Type=Filesystem;Path=" + root)
	if err != nil {
		t.Fatal(err)
	}
	if drv.ID() != ExternalStorageID || drv.Name() != "filesystem" {
		t.Fatalf("driver = %d %s", drv.ID(), drv.Name())
	}

	id := "AbCdEfGhIjKlMnOpQrStUv"
	if err := drv.Write(id, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "ab", "cd", id)); err != nil {
		t.Fatalf("expected sharded file path: %v", err)
	}
	ok, err := drv.Exists(id)
	if err != nil || !ok {
		t.Fatalf("exists = %v %v", ok, err)
	}
	b, err := drv.Read(id)
	if err != nil || string(b) != "hello" {
		t.Fatalf("read = %q %v", b, err)
	}
	if err := drv.Write(id, []byte("hello2")); err != nil {
		t.Fatal(err)
	}
	b, _ = drv.Read(id)
	if string(b) != "hello2" {
		t.Fatalf("updated read = %q", b)
	}
	if err := drv.Delete(id); err != nil {
		t.Fatal(err)
	}
	if err := drv.Delete(id); err != nil {
		t.Fatalf("delete missing should not error: %v", err)
	}
	ok, _ = drv.Exists(id)
	if ok {
		t.Fatal("should not exist after delete")
	}
	if _, err := drv.Read(id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read missing = %v", err)
	}

	// invalid config
	if _, err := NewS3(&Config{Type: "S3"}); err == nil {
		t.Fatal("expected bucket required error")
	}
	if _, err := NewS3(&Config{Type: "S3", Bucket: "b"}); err == nil {
		t.Fatal("expected region/endpoint required error")
	}
}

func TestS3Crud(t *testing.T) {
	endpoint := os.Getenv("TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("TEST_S3_ENDPOINT not set")
	}
	access := os.Getenv("TEST_S3_ACCESS_KEY")
	secret := os.Getenv("TEST_S3_SECRET_KEY")
	region := os.Getenv("TEST_S3_REGION")
	if region == "" {
		region = "us-east-1"
	}
	bucket := os.Getenv("TEST_S3_BUCKET")
	if bucket == "" {
		bucket = "joplin-test"
	}

	ep := strings.TrimPrefix(strings.TrimPrefix(endpoint, "http://"), "https://")
	secure := strings.HasPrefix(endpoint, "https://")
	admin, err := minio.New(ep, &minio.Options{
		Creds:        credentials.NewStaticV4(access, secret, ""),
		Secure:       secure,
		Region:       region,
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if exists, err := admin.BucketExists(t.Context(), bucket); err != nil {
		t.Fatal(err)
	} else if !exists {
		if err := admin.MakeBucket(t.Context(), bucket, minio.MakeBucketOptions{Region: region}); err != nil {
			t.Fatal(err)
		}
	}

	drv, err := NewS3(&Config{
		Type: "S3", Bucket: bucket, Region: region, AccessKeyID: access, SecretAccessKeyID: secret, Endpoint: endpoint,
	})
	if err != nil {
		t.Fatal(err)
	}
	id := "S3CrudAbCdEfGhIjKlMnOp"
	if err := drv.Write(id, []byte("s3 content")); err != nil {
		t.Fatal(err)
	}
	defer drv.Delete(id)
	ok, err := drv.Exists(id)
	if err != nil || !ok {
		t.Fatalf("exists = %v %v", ok, err)
	}
	b, err := drv.Read(id)
	if err != nil || string(b) != "s3 content" {
		t.Fatalf("read = %q %v", b, err)
	}
	if err := drv.Delete(id); err != nil {
		t.Fatal(err)
	}
	if _, err := drv.Read(id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read after delete = %v", err)
	}
}
