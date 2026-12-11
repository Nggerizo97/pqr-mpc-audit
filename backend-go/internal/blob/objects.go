package blob

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// ErrNotFound is returned when an object does not exist.
var ErrNotFound = errors.New("object not found")

func (l Local) path(key string) (string, error) {
	if strings.Contains(key, "..") || strings.HasPrefix(key, "/") || strings.Contains(key, "\\") || key == "" {
		return "", fmt.Errorf("invalid key")
	}
	root, err := filepath.Abs(l.Root)
	if err != nil {
		return "", err
	}
	target, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(key)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid key")
	}
	return target, nil
}

// Get reads at most max bytes of an object.
func (l Local) Get(_ context.Context, key string, max int64) ([]byte, error) {
	p, err := l.path(key)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if os.IsNotExist(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, max))
}

// PutTagged stores an object together with its tags (sidecar file).
func (l Local) PutTagged(ctx context.Context, key, contentType string, data []byte, tags map[string]string) error {
	if err := l.Put(ctx, key, contentType, data); err != nil {
		return err
	}
	return l.SetTags(ctx, key, tags)
}

// SetTags replaces the tag set (like S3 PutObjectTagging).
func (l Local) SetTags(_ context.Context, key string, tags map[string]string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return ErrNotFound
	}
	b, _ := json.Marshal(tags)
	return os.WriteFile(p+".tags.json", b, 0o600)
}

// GetTags returns the tag set.
func (l Local) GetTags(_ context.Context, key string) (map[string]string, error) {
	p, err := l.path(key)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return nil, ErrNotFound
	}
	tags := map[string]string{}
	if b, err := os.ReadFile(p + ".tags.json"); err == nil {
		_ = json.Unmarshal(b, &tags)
	}
	return tags, nil
}

// Delete removes the object and its tags.
func (l Local) Delete(_ context.Context, key string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	_ = os.Remove(p + ".tags.json")
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ExpireInbox emulates the S3 lifecycle rule locally: inbox objects older than
// maxAge are deleted. Returns how many were removed.
func (l Local) ExpireInbox(maxAge time.Duration) int {
	n := 0
	root := filepath.Join(l.Root, "tenants")
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.Contains(filepath.ToSlash(p), "/inbox/") {
			return nil
		}
		if time.Since(info.ModTime()) > maxAge {
			if os.Remove(p) == nil {
				n++
			}
		}
		return nil
	})
	return n
}

func encodeTags(tags map[string]string) string {
	keys := make([]string, 0, len(tags))
	for k := range tags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	v := url.Values{}
	for _, k := range keys {
		v.Set(k, tags[k])
	}
	return v.Encode()
}

func isNoSuchKey(err error) bool {
	var nsk *types.NoSuchKey
	var nf *types.NotFound
	return errors.As(err, &nsk) || errors.As(err, &nf) || strings.Contains(fmt.Sprint(err), "NoSuchKey")
}

// Get reads at most max bytes of an S3 object.
func (s S3) Get(ctx context.Context, key string, max int64) ([]byte, error) {
	if err := ValidateKey(key); err != nil {
		return nil, err
	}
	out, err := s.Client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.Bucket), Key: aws.String(key)})
	if isNoSuchKey(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	defer out.Body.Close()
	return io.ReadAll(io.LimitReader(out.Body, max))
}

// PutTagged writes an object with SSE and tags.
func (s S3) PutTagged(ctx context.Context, key, contentType string, data []byte, tags map[string]string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	_, err := s.Client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.Bucket), Key: aws.String(key), Body: bytes.NewReader(data), ContentType: aws.String(contentType),
		ServerSideEncryption: types.ServerSideEncryptionAes256, Tagging: aws.String(encodeTags(tags)),
	})
	return err
}

// SetTags replaces the object's tag set.
func (s S3) SetTags(ctx context.Context, key string, tags map[string]string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	set := make([]types.Tag, 0, len(tags))
	for k, v := range tags {
		set = append(set, types.Tag{Key: aws.String(k), Value: aws.String(v)})
	}
	_, err := s.Client.PutObjectTagging(ctx, &s3.PutObjectTaggingInput{Bucket: aws.String(s.Bucket), Key: aws.String(key), Tagging: &types.Tagging{TagSet: set}})
	if isNoSuchKey(err) {
		return ErrNotFound
	}
	return err
}

// GetTags returns the object's tags.
func (s S3) GetTags(ctx context.Context, key string) (map[string]string, error) {
	if err := ValidateKey(key); err != nil {
		return nil, err
	}
	out, err := s.Client.GetObjectTagging(ctx, &s3.GetObjectTaggingInput{Bucket: aws.String(s.Bucket), Key: aws.String(key)})
	if isNoSuchKey(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	tags := map[string]string{}
	for _, t := range out.TagSet {
		tags[aws.ToString(t.Key)] = aws.ToString(t.Value)
	}
	return tags, nil
}

// Delete removes an object.
func (s S3) Delete(ctx context.Context, key string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	_, err := s.Client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.Bucket), Key: aws.String(key)})
	return err
}

// PresignedPut is what a client needs to upload one object.
type PresignedPut struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
}

// Presigner issues short-lived upload URLs bound to one key, size and type.
type Presigner interface {
	PresignPut(ctx context.Context, key, contentType string, contentLength int64, tags map[string]string, ttl time.Duration) (PresignedPut, error)
}

// S3Presigner signs PUT URLs with SigV4. Content-Type, Content-Length, the
// SSE header and the tagging header are part of the signature, so S3 rejects
// an upload whose size, type, encryption or tags differ from what was approved.
type S3Presigner struct {
	Client *s3.Client
	Bucket string
}

func (p S3Presigner) PresignPut(ctx context.Context, key, contentType string, contentLength int64, tags map[string]string, ttl time.Duration) (PresignedPut, error) {
	req, err := s3.NewPresignClient(p.Client).PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(p.Bucket), Key: aws.String(key), ContentType: aws.String(contentType),
		ContentLength: aws.Int64(contentLength), ServerSideEncryption: types.ServerSideEncryptionAes256,
		Tagging: aws.String(encodeTags(tags)),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return PresignedPut{}, err
	}
	h := map[string]string{}
	for k, v := range req.SignedHeader {
		if lk := strings.ToLower(k); lk == "host" || lk == "content-length" {
			continue // set by the browser/HTTP client itself
		}
		h[k] = strings.Join(v, ",")
	}
	return PresignedPut{URL: req.URL, Method: req.Method, Headers: h}, nil
}

// LocalPresigner emulates S3 presigned PUTs for the local server: the token is
// an HMAC over {key, content type, length, tags, expiry}.
type LocalPresigner struct {
	BaseURL string
	Secret  []byte
}

// LocalUploadGrant is the signed content of a local upload token.
type LocalUploadGrant struct {
	Key           string            `json:"k"`
	ContentType   string            `json:"ct"`
	ContentLength int64             `json:"len"`
	Tags          map[string]string `json:"tags"`
	Expires       int64             `json:"exp"`
}

func (p LocalPresigner) sig(body string) string {
	m := hmac.New(sha256.New, p.Secret)
	m.Write([]byte("pqr-local-upload/v1|" + body))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (p LocalPresigner) PresignPut(_ context.Context, key, contentType string, contentLength int64, tags map[string]string, ttl time.Duration) (PresignedPut, error) {
	g := LocalUploadGrant{Key: key, ContentType: contentType, ContentLength: contentLength, Tags: tags, Expires: time.Now().Add(ttl).Unix()}
	b, _ := json.Marshal(g)
	body := base64.RawURLEncoding.EncodeToString(b)
	return PresignedPut{URL: strings.TrimRight(p.BaseURL, "/") + "/v1/pqr/upload/" + body + "." + p.sig(body), Method: "PUT",
		Headers: map[string]string{"Content-Type": contentType}}, nil
}

// Verify checks a local upload token.
func (p LocalPresigner) Verify(token string) (LocalUploadGrant, error) {
	body, sig, ok := strings.Cut(token, ".")
	if !ok || !hmac.Equal([]byte(p.sig(body)), []byte(sig)) {
		return LocalUploadGrant{}, errors.New("invalid upload token")
	}
	b, err := base64.RawURLEncoding.DecodeString(body)
	var g LocalUploadGrant
	if err != nil || json.Unmarshal(b, &g) != nil {
		return LocalUploadGrant{}, errors.New("invalid upload token")
	}
	if time.Now().Unix() > g.Expires {
		return LocalUploadGrant{}, errors.New("upload URL expired")
	}
	return g, nil
}

// TenantPrefix is the only prefix a purge may delete.
func TenantPrefix(tenantID string) (string, error) {
	if tenantID == "" || strings.ContainsAny(tenantID, "/.\\ ") {
		return "", fmt.Errorf("invalid tenant id")
	}
	return "tenants/" + tenantID + "/", nil
}

// DeletePrefix removes every file under prefix and returns how many were removed.
func (l Local) DeletePrefix(_ context.Context, prefix string) (int, error) {
	p, err := l.path(strings.TrimSuffix(prefix, "/"))
	if err != nil {
		return 0, err
	}
	n := 0
	_ = filepath.Walk(p, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && !strings.HasSuffix(info.Name(), ".tags.json") {
			n++
		}
		return nil
	})
	if err := os.RemoveAll(p); err != nil {
		return 0, err
	}
	return n, nil
}

// DeletePrefix removes every object version under prefix (ListObjectVersions
// also works on unversioned buckets), so enabling versioning later cannot
// leave purged personal data behind.
func (s S3) DeletePrefix(ctx context.Context, prefix string) (int, error) {
	n := 0
	p := s3.NewListObjectVersionsPaginator(s.Client, &s3.ListObjectVersionsInput{Bucket: aws.String(s.Bucket), Prefix: aws.String(prefix)})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return n, err
		}
		var ids []types.ObjectIdentifier
		for _, v := range page.Versions {
			ids = append(ids, types.ObjectIdentifier{Key: v.Key, VersionId: v.VersionId})
		}
		for _, m := range page.DeleteMarkers {
			ids = append(ids, types.ObjectIdentifier{Key: m.Key, VersionId: m.VersionId})
		}
		for i := 0; i < len(ids); i += 1000 {
			batch := ids[i:min(i+1000, len(ids))]
			out, err := s.Client.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: aws.String(s.Bucket),
				Delete: &types.Delete{Objects: batch, Quiet: aws.Bool(true)}})
			if err != nil {
				return n, err
			}
			if len(out.Errors) > 0 {
				return n, fmt.Errorf("s3 delete: %d objects failed (%s)", len(out.Errors), aws.ToString(out.Errors[0].Code))
			}
			n += len(batch)
		}
	}
	return n, nil
}
