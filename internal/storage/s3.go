package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type S3 struct {
	client *minio.Client
	bucket string
}

func NewS3(cfg *Config) (*S3, error) {
	if cfg.Bucket == "" {
		return nil, fmt.Errorf("Bucket must be set for S3 storage driver")
	}
	endpoint := cfg.Endpoint
	secure := true
	if endpoint == "" {
		if cfg.Region == "" {
			return nil, fmt.Errorf("Region or Endpoint must be set for S3 storage driver")
		}
		endpoint = "s3." + cfg.Region + ".amazonaws.com"
	} else if strings.Contains(endpoint, "://") {
		u, err := url.Parse(endpoint)
		if err != nil {
			return nil, err
		}
		secure = u.Scheme != "http"
		endpoint = u.Host
	}
	client, err := minio.New(endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKeyID, ""),
		Secure:       secure,
		Region:       cfg.Region,
		BucketLookup: minio.BucketLookupAuto,
	})
	if err != nil {
		return nil, err
	}
	return &S3{client: client, bucket: cfg.Bucket}, nil
}

func (s *S3) ID() int      { return ExternalStorageID }
func (s *S3) Name() string { return "s3" }

func (s *S3) Write(itemID string, content []byte) error {
	_, err := s.client.PutObject(context.Background(), s.bucket, itemID, bytes.NewReader(content), int64(len(content)), minio.PutObjectOptions{
		ContentType: "application/octet-stream",
	})
	return err
}

func (s *S3) Read(itemID string) ([]byte, error) {
	obj, err := s.client.GetObject(context.Background(), s.bucket, itemID, minio.GetObjectOptions{})
	if err != nil {
		return nil, mapS3Error(itemID, err)
	}
	defer obj.Close()
	b, err := io.ReadAll(obj)
	if err != nil {
		return nil, mapS3Error(itemID, err)
	}
	return b, nil
}

func (s *S3) Delete(itemID string) error {
	err := s.client.RemoveObject(context.Background(), s.bucket, itemID, minio.RemoveObjectOptions{})
	if err != nil {
		return mapS3Error(itemID, err)
	}
	return nil
}

func (s *S3) Exists(itemID string) (bool, error) {
	_, err := s.client.StatObject(context.Background(), s.bucket, itemID, minio.StatObjectOptions{})
	if err != nil {
		resp := minio.ToErrorResponse(err)
		if resp.Code == "NoSuchKey" || resp.Code == "NotFound" {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func mapS3Error(itemID string, err error) error {
	resp := minio.ToErrorResponse(err)
	if resp.Code == "NoSuchKey" || resp.Code == "NotFound" {
		return ErrNotFound
	}
	return fmt.Errorf("S3 error for %s: %w", itemID, err)
}
