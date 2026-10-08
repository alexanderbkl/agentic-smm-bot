// Package storage contains ports.ObjectStorage adapters for uploading
// locally generated assets somewhere publicly reachable over HTTPS.
package storage

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// S3Config configures the S3Storage adapter. It works against AWS S3 as
// well as S3-compatible providers (e.g. Cloudflare R2, MinIO) by allowing a
// custom Endpoint and a PublicBaseURL distinct from the API endpoint.
type S3Config struct {
	Bucket string
	Region string
	// Endpoint overrides the S3 API endpoint, for S3-compatible providers
	// (e.g. Cloudflare R2's "https://<account-id>.r2.cloudflarestorage.com").
	// Leave empty to use AWS S3's default endpoints.
	Endpoint string
	// PublicBaseURL is the base URL uploaded objects are publicly served
	// from (e.g. a CDN domain or R2 public bucket URL, "https://cdn.example.com").
	// The uploaded object's key is appended to it. Required.
	PublicBaseURL   string
	AccessKeyID     string
	SecretAccessKey string
	// UsePathStyle forces path-style addressing (bucket in the URL path
	// instead of a subdomain), which most S3-compatible providers require.
	UsePathStyle bool
}

// S3Storage is the ports.ObjectStorage adapter backed by Amazon S3 (or an
// S3-compatible provider).
type S3Storage struct {
	client        *s3.Client
	presigner     *s3.PresignClient
	bucket        string
	publicBaseURL string
}

// NewS3Storage builds an S3Storage from cfg. It fails fast if Bucket or
// PublicBaseURL are missing, since every upload needs both.
func NewS3Storage(ctx context.Context, cfg S3Config) (*S3Storage, error) {
	if cfg.Bucket == "" {
		return nil, fmt.Errorf("s3 bucket is required")
	}
	if cfg.PublicBaseURL == "" {
		return nil, fmt.Errorf("s3 public base url is required")
	}

	loadOpts := []func(*awsconfig.LoadOptions) error{}
	if cfg.Region != "" {
		loadOpts = append(loadOpts, awsconfig.WithRegion(cfg.Region))
	}
	if cfg.AccessKeyID != "" && cfg.SecretAccessKey != "" {
		loadOpts = append(loadOpts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		))
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, loadOpts...)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = &cfg.Endpoint
		}
		o.UsePathStyle = cfg.UsePathStyle
	})

	return &S3Storage{
		client:        client,
		presigner:     s3.NewPresignClient(client),
		bucket:        cfg.Bucket,
		publicBaseURL: strings.TrimRight(cfg.PublicBaseURL, "/"),
	}, nil
}

// UploadPublic implements ports.ObjectStorage by uploading data to the
// configured bucket under key, then returning its public URL derived from
// PublicBaseURL.
func (s *S3Storage) UploadPublic(ctx context.Context, key string, data []byte, contentType string) (string, error) {
	key = strings.TrimLeft(key, "/")

	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      &s.bucket,
		Key:         &key,
		Body:        bytes.NewReader(data),
		ContentType: &contentType,
	})
	if err != nil {
		return "", fmt.Errorf("upload object to s3: %w", err)
	}

	return fmt.Sprintf("%s/%s", s.publicBaseURL, key), nil
}

// PresignGetURL implements ports.ObjectStorage by returning a temporary
// presigned GET URL for the object stored under key.
func (s *S3Storage) PresignGetURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	key = strings.TrimLeft(key, "/")

	req, err := s.presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: &s.bucket,
		Key:    &key,
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("presign s3 get object: %w", err)
	}
	return req.URL, nil
}
