package security

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/kms/types"
)

// Ciphertext prefixes. Nothing without one of these prefixes is ever
// considered encrypted.
const (
	// PrefixAESGCM: AES-256-GCM with a static 32-byte key (local mode).
	PrefixAESGCM = "enc:v1:"
	// PrefixKMSEnvelope: per-record data key from KMS GenerateDataKey,
	// stored wrapped next to the AES-256-GCM ciphertext.
	PrefixKMSEnvelope = "enc:v1k:"
)

// ErrNotEncrypted is returned when Open receives a value without a known prefix.
var ErrNotEncrypted = errors.New("value is not an encrypted blob")

// Cipher seals small PII strings. aad binds a ciphertext to its tenant and
// field (e.g. "tenant-1|pqr.remitterEmail"), so blobs cannot be swapped
// between rows or tenants.
type Cipher interface {
	Seal(ctx context.Context, plaintext, aad string) (string, error)
	Open(ctx context.Context, blob, aad string) (string, error)
}

// IsEncrypted reports whether s carries a ciphertext prefix.
func IsEncrypted(s string) bool {
	return strings.HasPrefix(s, PrefixAESGCM) || strings.HasPrefix(s, PrefixKMSEnvelope)
}

func gcmSeal(key []byte, plaintext, aad string) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return g.Seal(nonce, nonce, []byte(plaintext), []byte(aad)), nil
}

func gcmOpen(key, sealed []byte, aad string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(sealed) < g.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	pt, err := g.Open(nil, sealed[:g.NonceSize()], sealed[g.NonceSize():], []byte(aad))
	if err != nil {
		return "", errors.New("decryption failed (wrong key or tampered/misbound ciphertext)")
	}
	return string(pt), nil
}

// AESGCMCipher uses one 32-byte data encryption key (PII_ENCRYPTION_KEY).
type AESGCMCipher struct{ key []byte }

// NewAESGCMCipher requires exactly 32 bytes.
func NewAESGCMCipher(key []byte) (*AESGCMCipher, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("PII_ENCRYPTION_KEY must decode to 32 bytes, got %d", len(key))
	}
	return &AESGCMCipher{key: append([]byte(nil), key...)}, nil
}

func (c *AESGCMCipher) Seal(_ context.Context, plaintext, aad string) (string, error) {
	sealed, err := gcmSeal(c.key, plaintext, aad)
	if err != nil {
		return "", err
	}
	return PrefixAESGCM + base64.StdEncoding.EncodeToString(sealed), nil
}

func (c *AESGCMCipher) Open(_ context.Context, blob, aad string) (string, error) {
	if !strings.HasPrefix(blob, PrefixAESGCM) {
		return "", ErrNotEncrypted
	}
	sealed, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(blob, PrefixAESGCM))
	if err != nil {
		return "", err
	}
	return gcmOpen(c.key, sealed, aad)
}

// KMSAPI is the subset of the KMS client used by KMSEnvelopeCipher.
type KMSAPI interface {
	GenerateDataKey(ctx context.Context, in *kms.GenerateDataKeyInput, optFns ...func(*kms.Options)) (*kms.GenerateDataKeyOutput, error)
	Decrypt(ctx context.Context, in *kms.DecryptInput, optFns ...func(*kms.Options)) (*kms.DecryptOutput, error)
}

// KMSEnvelopeCipher generates a fresh data key per value. Writers only need
// kms:GenerateDataKey; only the function allowed kms:Decrypt on the KMS key
// (pqr-close-notifier for PII) can ever read the plaintext back.
type KMSEnvelopeCipher struct {
	Client KMSAPI
	KeyID  string
}

func encCtx(aad string) map[string]string { return map[string]string{"pqr:aad": aad} }

func (c *KMSEnvelopeCipher) Seal(ctx context.Context, plaintext, aad string) (string, error) {
	dk, err := c.Client.GenerateDataKey(ctx, &kms.GenerateDataKeyInput{
		KeyId: aws.String(c.KeyID), KeySpec: types.DataKeySpecAes256, EncryptionContext: encCtx(aad),
	})
	if err != nil {
		return "", fmt.Errorf("kms GenerateDataKey: %w", err)
	}
	defer clear(dk.Plaintext)
	sealed, err := gcmSeal(dk.Plaintext, plaintext, aad)
	if err != nil {
		return "", err
	}
	return PrefixKMSEnvelope + base64.StdEncoding.EncodeToString(dk.CiphertextBlob) + ":" + base64.StdEncoding.EncodeToString(sealed), nil
}

func (c *KMSEnvelopeCipher) Open(ctx context.Context, blob, aad string) (string, error) {
	if !strings.HasPrefix(blob, PrefixKMSEnvelope) {
		return "", ErrNotEncrypted
	}
	wrapped, sealedB64, ok := strings.Cut(strings.TrimPrefix(blob, PrefixKMSEnvelope), ":")
	if !ok {
		return "", errors.New("malformed envelope")
	}
	wk, err1 := base64.StdEncoding.DecodeString(wrapped)
	sealed, err2 := base64.StdEncoding.DecodeString(sealedB64)
	if err1 != nil || err2 != nil {
		return "", errors.New("malformed envelope")
	}
	out, err := c.Client.Decrypt(ctx, &kms.DecryptInput{CiphertextBlob: wk, EncryptionContext: encCtx(aad), KeyId: aws.String(c.KeyID)})
	if err != nil {
		return "", fmt.Errorf("kms Decrypt: %w", err)
	}
	defer clear(out.Plaintext)
	return gcmOpen(out.Plaintext, sealed, aad)
}

// AAD builds the associated data that binds a ciphertext to tenant and field.
func AAD(tenantID, field string) string { return tenantID + "|" + field }
