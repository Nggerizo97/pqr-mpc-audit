package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/auth"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
)

// CreditPack is a purchasable bundle.
type CreditPack struct {
	ID        string  `json:"id"`
	Credits   int     `json:"credits"`
	AmountUSD float64 `json:"amountUsd"`
	Label     string  `json:"label"`
}

// Packs offered by the gateway simulator.
var Packs = []CreditPack{
	{"starter", 50, 25, "Starter · 50 PQR"},
	{"growth", 200, 80, "Growth · 200 PQR"},
	{"scale", 1000, 300, "Scale · 1.000 PQR"},
}

// PaymentEvent mirrors the shape of a Wompi/Stripe "transaction approved" webhook.
type PaymentEvent struct {
	Event     string  `json:"event"`   // transaction.updated
	Gateway   string  `json:"gateway"` // WOMPI_SIM | STRIPE_SIM
	Reference string  `json:"reference"`
	Status    string  `json:"status"` // APPROVED | DECLINED | PENDING
	TenantID  string  `json:"tenantId"`
	Credits   int     `json:"credits"`
	AmountUSD float64 `json:"amountUsd"`
}

// SignatureHeader carries "sha256=<hex HMAC of the raw body>".
const SignatureHeader = "X-Signature"

// Sign returns the signature header value for body.
func Sign(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// TopUpResult is returned by the billing webhook.
type TopUpResult struct {
	Applied      bool                 `json:"applied"`
	Duplicate    bool                 `json:"duplicate"`
	BalanceAfter int                  `json:"balanceAfter"`
	Entry        *domain.BillingEntry `json:"entry,omitempty"`
}

// HandlePaymentWebhook verifies the HMAC signature over the raw body and
// applies the credit top-up exactly once per reference.
func (d *Deps) HandlePaymentWebhook(ctx context.Context, body []byte, signature string) (TopUpResult, *APIError) {
	return d.handlePayment(ctx, body, signature, auth.Principal{UserID: "payment-gateway"}, "payment-gateway")
}

func (d *Deps) handlePayment(ctx context.Context, body []byte, signature string, actor auth.Principal, source string) (TopUpResult, *APIError) {
	if d.Config.BillingWebhookSecret == "" {
		return TopUpResult{}, apiErr(500, "misconfigured", "billing webhook secret not configured")
	}
	if !hmac.Equal([]byte(Sign(d.Config.BillingWebhookSecret, body)), []byte(strings.TrimSpace(signature))) {
		return TopUpResult{}, apiErr(http.StatusUnauthorized, "invalid_signature", "webhook signature verification failed")
	}
	var ev PaymentEvent
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ev); err != nil || dec.More() || dec.Decode(&struct{}{}) != io.EOF {
		return TopUpResult{}, apiErr(400, "validation_error", "invalid event JSON")
	}
	if ev.Event != "transaction.updated" || (ev.Gateway != "WOMPI_SIM" && ev.Gateway != "STRIPE_SIM") ||
		!validBillingRef(ev.Reference) || ev.TenantID == "" || len(ev.TenantID) > 128 ||
		(ev.Status != "APPROVED" && ev.Status != "DECLINED" && ev.Status != "PENDING") {
		return TopUpResult{}, apiErr(400, "validation_error", "invalid simulated payment event")
	}
	if !matchesCreditPack(ev.Credits, ev.AmountUSD) {
		return TopUpResult{}, apiErr(400, "validation_error", "credits and amount must match an available pack")
	}
	if ev.Status != "APPROVED" {
		return TopUpResult{Applied: false}, nil // acknowledged, nothing to do
	}
	bal, err := d.Store.AddCreditsAtomic(ctx, ev.TenantID, ev.Credits, ev.Reference)
	if errors.Is(err, repository.ErrDuplicateReference) {
		return TopUpResult{Duplicate: true, BalanceAfter: bal}, nil
	}
	if errors.Is(err, repository.ErrNotFound) {
		return TopUpResult{}, apiErr(404, "not_found", "tenant not found")
	}
	if errors.Is(err, repository.ErrConflict) {
		return TopUpResult{}, apiErr(http.StatusConflict, "service_canceled", "This workspace's service has been canceled; top-ups are disabled.")
	}
	if err != nil {
		return TopUpResult{}, apiErr(500, "internal", "could not apply top-up")
	}
	e := domain.BillingEntry{
		ID: repository.NewID(), TenantID: ev.TenantID, TransactionType: domain.TxTopUpSimulated,
		CreditsDelta: ev.Credits, BalanceAfter: bal, AmountUSD: ev.AmountUSD, ReferenceCode: ev.Reference, CreatedAt: d.now(),
	}
	_ = d.Store.AppendLedger(ctx, e)
	d.Audit(ctx, ev.TenantID, actor.UserID, actor.MaskedEmail, domain.AuditCreditsToppedUp, ev.Reference, source)
	return TopUpResult{Applied: true, BalanceAfter: bal, Entry: &e}, nil
}

func validBillingRef(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == ':') {
			return false
		}
	}
	return true
}

func matchesCreditPack(credits int, amountUSD float64) bool {
	if math.IsNaN(amountUSD) || math.IsInf(amountUSD, 0) {
		return false
	}
	amountCents := int64(math.Round(amountUSD * 100))
	for _, pack := range Packs {
		if credits == pack.Credits && amountCents == int64(math.Round(pack.AmountUSD*100)) {
			return true
		}
	}
	return false
}

// SimulateCheckout plays the role of the payment gateway for an authenticated
// tenant: it creates an APPROVED event for a pack, signs it with the webhook
// secret and feeds it through the same verification path as a real gateway.
func (d *Deps) SimulateCheckout(ctx context.Context, p auth.Principal, packID, source string) (TopUpResult, *APIError) {
	tenantID := p.TenantID
	var pack *CreditPack
	for i := range Packs {
		if Packs[i].ID == packID {
			pack = &Packs[i]
		}
	}
	if pack == nil {
		return TopUpResult{}, apiErr(400, "validation_error", "unknown pack")
	}
	ev := PaymentEvent{
		Event: "transaction.updated", Gateway: "WOMPI_SIM", Status: "APPROVED", TenantID: tenantID,
		Reference: fmt.Sprintf("SIM-%s-%s", strings.ToUpper(pack.ID), repository.NewID()[:8]),
		Credits:   pack.Credits, AmountUSD: pack.AmountUSD,
	}
	body, _ := json.Marshal(ev)
	return d.handlePayment(ctx, body, Sign(d.Config.BillingWebhookSecret, body), p, source)
}
