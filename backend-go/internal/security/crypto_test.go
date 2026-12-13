package security

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/kms"
)

var pepper = []byte("0123456789abcdef0123456789abcdef-test-pepper")

func TestKeyHasherHMACSHA3(t *testing.T) {
	if _, err := NewKeyHasher([]byte("short")); err == nil {
		t.Fatal("short pepper must be refused")
	}
	h, _ := NewKeyHasher(pepper)
	a := h.HashAPIKey("sk_live_abc")
	if len(a) != 128 || a != h.HashAPIKey("sk_live_abc") || a == h.HashAPIKey("sk_live_abd") {
		t.Fatalf("bad digest %s", a)
	}
	other, _ := NewKeyHasher(append([]byte("x"), pepper...))
	if other.HashAPIKey("sk_live_abc") == a {
		t.Fatal("digest must depend on the pepper")
	}
	if h.EmailIndex(" Ana@Example.co ") != h.EmailIndex("ana@example.co") || h.EmailIndex("ana@example.co") == a {
		t.Fatal("email index must be normalized and domain-separated from API keys")
	}
}

func TestPasswords(t *testing.T) {
	phc := HashPassword("Corr3ct-Horse")
	if !strings.HasPrefix(phc, "$argon2id$") || !VerifyPassword("Corr3ct-Horse", phc) || VerifyPassword("wrong", phc) {
		t.Fatal("argon2id round trip failed")
	}
	if VerifyPassword("anything", "") {
		t.Fatal("empty hash must never verify")
	}
	if ValidatePassword("short") == nil || ValidatePassword("alllowercaseletters") == nil || ValidatePassword("Sandbox-Demo-2026") != nil {
		t.Fatal("password policy wrong")
	}
}

func TestMasking(t *testing.T) {
	cases := map[string]string{
		"jorge.restrepo@example.co": "j***o@e******.co",
		"camila.torres@empresa.co":  "c***s@e******.co",
		"a@b.co":                    "a***@b*.co",
		"not-an-email":              "***",
	}
	for in, want := range cases {
		if got := MaskEmail(in); got != want {
			t.Errorf("MaskEmail(%q)=%q want %q", in, got, want)
		}
	}
	if got := MaskName("Ana María Gómez"); got != "A** M**** G****" {
		t.Errorf("MaskName=%q", got)
	}
	if got := MaskURL("https://mcp.acme-backoffice.co/rpc/v2"); got != "https://mcp.••••••••.co/••••" {
		t.Errorf("MaskURL=%q", got)
	}
	if got := ShortUserID("usr_8f2a91c0d3"); got != "usr_8f2a" {
		t.Errorf("ShortUserID=%q", got)
	}
}

func TestAESGCMCipherBindsAAD(t *testing.T) {
	ctx := context.Background()
	if _, err := NewAESGCMCipher([]byte("too short")); err == nil {
		t.Fatal("expected key length error")
	}
	c, _ := NewAESGCMCipher([]byte("0123456789abcdef0123456789abcdef"))
	blob, err := c.Seal(ctx, "ana.gomez@example.co", AAD("t1", "pqr.remitterEmail"))
	if err != nil || !strings.HasPrefix(blob, PrefixAESGCM) || strings.Contains(blob, "ana") {
		t.Fatalf("blob=%s err=%v", blob, err)
	}
	if pt, err := c.Open(ctx, blob, AAD("t1", "pqr.remitterEmail")); err != nil || pt != "ana.gomez@example.co" {
		t.Fatalf("open: %q %v", pt, err)
	}
	if _, err := c.Open(ctx, blob, AAD("t2", "pqr.remitterEmail")); err == nil {
		t.Fatal("ciphertext moved to another tenant must not decrypt")
	}
	if _, err := c.Open(ctx, "ana@example.co", "x"); err != ErrNotEncrypted {
		t.Fatal("plaintext must not be accepted as ciphertext")
	}
}

// fakeKMS simulates KMS envelope operations with a local master key.
type fakeKMS struct{ master *AESGCMCipher }

func (f fakeKMS) GenerateDataKey(ctx context.Context, in *kms.GenerateDataKeyInput, _ ...func(*kms.Options)) (*kms.GenerateDataKeyOutput, error) {
	dk := []byte(RandomHex(16)) // 32 bytes
	wrapped, _ := f.master.Seal(ctx, string(dk), in.EncryptionContext["pqr:aad"])
	return &kms.GenerateDataKeyOutput{Plaintext: dk, CiphertextBlob: []byte(wrapped)}, nil
}

func (f fakeKMS) Decrypt(ctx context.Context, in *kms.DecryptInput, _ ...func(*kms.Options)) (*kms.DecryptOutput, error) {
	pt, err := f.master.Open(ctx, string(in.CiphertextBlob), in.EncryptionContext["pqr:aad"])
	return &kms.DecryptOutput{Plaintext: []byte(pt)}, err
}

func TestKMSEnvelopeCipher(t *testing.T) {
	ctx := context.Background()
	master, _ := NewAESGCMCipher([]byte("fedcba9876543210fedcba9876543210"))
	c := &KMSEnvelopeCipher{Client: fakeKMS{master}, KeyID: "alias/test"}
	blob, err := c.Seal(ctx, "esp@empresa.co", AAD("t1", "area.specialistEmail"))
	if err != nil || !strings.HasPrefix(blob, PrefixKMSEnvelope) {
		t.Fatalf("%s %v", blob, err)
	}
	if pt, err := c.Open(ctx, blob, AAD("t1", "area.specialistEmail")); err != nil || pt != "esp@empresa.co" {
		t.Fatalf("%q %v", pt, err)
	}
	if _, err := c.Open(ctx, blob, AAD("t9", "area.specialistEmail")); err == nil {
		t.Fatal("encryption context must be enforced")
	}
}

func TestRedactEmails(t *testing.T) {
	got := RedactEmails("Escríbanme a jorge.restrepo@example.co o a camila.torres@empresa.co, gracias.")
	if got != "Escríbanme a j***o@e******.co o a c***s@e******.co, gracias." {
		t.Fatalf("got %q", got)
	}
}

func TestRedactEmailsWithUnderscores(t *testing.T) {
	if got := RedactEmails("contacto: maria_del_c@example.co"); strings.Contains(got, "maria_del") || strings.Contains(got, "del_c@") {
		t.Errorf("underscore address not fully masked: %q", got)
	}
}
