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

// Raw PQR attachments (tenants/{tenantId}/pqr/{caseId}/...: uploaded PDFs and
// files sent through the webhook) carry this tag; an S3 lifecycle rule deletes
// tagged objects 30 days after creation, and the bucket policy rejects untagged
// attachment writes. Audit reports (tenants/{tenantId}/audit/) are not tagged.
const (
	RetentionTagKey   = "pqr-retention"
	RetentionTagValue = "raw-30d"
)

// IsRawAttachment reports whether key is a raw attachment covered by the 30-day rule.
func IsRawAttachment(key string) bool {
	parts := strings.SplitN(key, "/", 4)
	return len(parts) == 4 && parts[0] == "tenants" && parts[2] == "pqr"
}

// Store persists opaque objects under tenant-scoped keys.
type Store interface {
	Put(ctx context.Context, key, contentType string, data []byte) error
}

// ValidateKey enforces tenant-scoped object paths and rejects traversal,
// backslashes, empty segments, and control characters before touching disk or S3.
func ValidateKey(key string) error {
	if key == "" || len(key) > 512 || strings.HasPrefix(key, "/") || strings.Contains(key, "\\") ||
		strings.Contains(key, "..") || strings.Contains(key, "//") {
		return fmt.Errorf("invalid key")
	}
	for _, r := range key {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("invalid key")
		}
	}
	parts := strings.Split(key, "/")
	if len(parts) < 3 || parts[0] != "tenants" || parts[1] == "" {
		return fmt.Errorf("key must be scoped under tenants/{tenantId}/")
	}
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("invalid key segment")
		}
	}
	return nil
}

// Local writes objects under a root directory.
type Local struct{ Root string }

func (l Local) Put(_ context.Context, key, _ string, data []byte) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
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
	if err := ValidateKey(key); err != nil {
		return err
	}
	in := &s3.PutObjectInput{
		Bucket: aws.String(s.Bucket), Key: aws.String(key), Body: bytes.NewReader(data),
		ContentType: aws.String(contentType), ServerSideEncryption: types.ServerSideEncryptionAes256,
	}
	if IsRawAttachment(key) {
		in.Tagging = aws.String(RetentionTagKey + "=" + RetentionTagValue)
	}
	_, err := s.Client.PutObject(ctx, in)
	return err
}
