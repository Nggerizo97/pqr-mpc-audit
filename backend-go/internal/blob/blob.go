// Package blob stores attachments and audit reports (local disk or Amazon S3).
package blob

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// Store persists opaque objects under tenant-scoped keys.
type Store interface {
	Put(ctx context.Context, key, contentType string, data []byte) error
}

// Local writes objects under a root directory.
type Local struct{ Root string }

func (l Local) Put(_ context.Context, key, _ string, data []byte) error {
	clean := filepath.Clean("/" + key)
	if strings.Contains(key, "..") {
		return fmt.Errorf("invalid key")
	}
	p := filepath.Join(l.Root, clean)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o600)
}

// S3 writes objects to the Amplify Storage bucket with SSE.
type S3 struct {
	Client *s3.Client
	Bucket string
}

func (s S3) Put(ctx context.Context, key, contentType string, data []byte) error {
	_, err := s.Client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.Bucket), Key: aws.String(key), Body: bytes.NewReader(data),
		ContentType: aws.String(contentType), ServerSideEncryption: types.ServerSideEncryptionAes256,
	})
	return err
}
