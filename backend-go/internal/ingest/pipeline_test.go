package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/blob"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/domain"
)

type fakeForwarder struct {
	mu     sync.Mutex
	calls  []domain.IngestRequest
	status int
}

func (f *fakeForwarder) Forward(_ context.Context, tenantID, uploadID string, req domain.IngestRequest, _ Format) (ForwardResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)
	st := f.status
	if st == 0 {
		st = 202
	}
	return ForwardResult{HTTPStatus: st, CaseID: "case-" + uploadID[:8], ErrorCode: "x", ErrorMessage: "y"}, nil
}

const tenant = "tenant-0001-abcd"

func newPipeline(t *testing.T) (*Pipeline, blob.Local, *fakeForwarder) {
	store := blob.Local{Root: t.TempDir()}
	fw := &fakeForwarder{}
	return &Pipeline{Objects: store, Extractor: NewExtractor(nil), Forwarder: fw}, store, fw
}

func upload(t *testing.T, s blob.Local, id string, data []byte) string {
	key := InboxKey(tenant, id)
	if err := s.PutTagged(context.Background(), key, "application/octet-stream", data, map[string]string{InboxTagKey: InboxTagValue}); err != nil {
		t.Fatal(err)
	}
	return key
}

func uid(n int) string { return fmt.Sprintf("%08x-0000-4000-8000-%012x", n, n) }

func TestInboxKeyBinding(t *testing.T) {
	if _, _, ok := ParseInboxKey("tenants/" + tenant + "/inbox/../../other/inbox/" + uid(1) + ".upload"); ok {
		t.Fatal("path traversal key accepted")
	}
	if _, _, ok := ParseInboxKey("tenants/" + tenant + "/pqr/" + uid(1) + ".upload"); ok {
		t.Fatal("non-inbox key accepted")
	}
	tid, id, ok := ParseInboxKey(InboxKey(tenant, uid(7)))
	if !ok || tid != tenant || id != uid(7) {
		t.Fatal("valid key rejected")
	}
}

func TestPipelineProcessesAndTagsForTheWorker(t *testing.T) {
	p, s, fw := newPipeline(t)
	ctx := context.Background()
	key := upload(t, s, uid(1), docx(t, complaint...))
	outs, err := p.Handle(ctx, S3EventFor("bucket", key, 100))
	if err != nil || len(outs) != 1 || outs[0].Status != StatusDone || outs[0].CaseID == "" {
		t.Fatalf("%+v %v", outs, err)
	}
	if len(fw.calls) != 1 || fw.calls[0].RemitterEmail != "ana.gomez@example.co" || fw.calls[0].CustomerRef != "APT-1204" {
		t.Fatalf("forwarded: %+v", fw.calls)
	}
	// The worker deletes (valid PQR) or quarantines (irrelevant) it after classification.
	if tags, err := s.GetTags(ctx, key); err != nil || tags[TagStatus] != StatusDone || tags[InboxTagKey] != InboxTagValue {
		t.Fatalf("ingested upload must stay tagged for the worker: %v %v", tags, err)
	}
	// At-least-once delivery: a redelivered event does not ingest twice.
	if outs, _ := p.Handle(ctx, S3EventFor("bucket", key, 100)); len(outs) != 1 || outs[0].Status != StatusDone || len(fw.calls) != 1 {
		t.Fatalf("redelivery: %+v calls=%d", outs, len(fw.calls))
	}
}

func TestPipelineRejectsAndQuarantines(t *testing.T) {
	p, s, fw := newPipeline(t)
	ctx := context.Background()
	cases := map[string][]byte{
		ReasonExecutable:    []byte("MZ\x90\x00 fake docx"),
		ReasonMacros:        zipOf(t, map[string]string{"word/document.xml": "<w:document/>", "word/vbaProject.bin": "x"}),
		ReasonMissingFields: []byte("hola\nqueja\ncobro\ndoble\nmalo\nya pago"), // no line long enough for a subject
		ReasonPdfActive:     []byte("%PDF-1.7\n<< /OpenAction << /S /JavaScript /JS (x) >> >>"),
	}
	n := 10
	for reason, data := range cases {
		n++
		key := upload(t, s, uid(n), data)
		outs, err := p.Handle(ctx, S3EventFor("bucket", key, int64(len(data))))
		if err != nil || outs[0].Status != StatusRejectd || outs[0].Reason != reason {
			t.Fatalf("%s: %+v %v", reason, outs, err)
		}
		tags, err := s.GetTags(ctx, key)
		if err != nil || tags[TagStatus] != StatusRejectd || tags[TagReason] != reason || tags[InboxTagKey] != InboxTagValue {
			t.Fatalf("%s: quarantine tags %v %v", reason, tags, err)
		}
	}
	if len(fw.calls) != 0 {
		t.Fatal("rejected documents must never reach the ingest webhook")
	}
	// Keys outside the inbox are ignored.
	if outs, _ := p.Handle(ctx, S3EventFor("bucket", "tenants/"+tenant+"/audit/x.json", 10)); outs[0].Status != "ignored" {
		t.Fatalf("%+v", outs)
	}
}

func TestPipelineNoCreditsAndTransientErrors(t *testing.T) {
	p, s, fw := newPipeline(t)
	ctx := context.Background()
	fw.status = 402
	key := upload(t, s, uid(20), []byte(strings.Join(complaint, "\n")))
	outs, _ := p.Handle(ctx, S3EventFor("b", key, 10))
	if outs[0].Reason != ReasonNoCredits {
		t.Fatalf("%+v", outs)
	}
	fw.status = 503
	key = upload(t, s, uid(21), []byte(strings.Join(complaint, "\n")))
	if _, err := p.Handle(ctx, S3EventFor("b", key, 10)); err == nil {
		t.Fatal("5xx from ingest must be returned so the event is retried")
	}
	if tags, _ := s.GetTags(ctx, key); tags[TagStatus] != "" {
		t.Fatal("transient failure must leave the object untagged for the retry")
	}
}

func TestPipelineConcurrentUploads(t *testing.T) {
	p, s, fw := newPipeline(t)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		key := upload(t, s, uid(100+i), xlsx(t, [][]string{{"Correo", fmt.Sprintf("user%d@example.co", i)}, {"Asunto", "Cobro duplicado en factura"}, {"Detalle", "Solicito revisión del cobro."}}))
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := p.Handle(context.Background(), S3EventFor("b", key, 10)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(fw.calls) != 16 {
		t.Fatalf("calls=%d", len(fw.calls))
	}
}

func TestParseEventBridgeEvent(t *testing.T) {
	raw := json.RawMessage(`{"detail-type":"Object Created","source":"aws.s3","detail":{"bucket":{"name":"b"},"object":{"key":"tenants/x/inbox/y.upload","size":42}}}`)
	objs, err := ParseEvent(raw)
	if err != nil || len(objs) != 1 || objs[0].Key != "tenants/x/inbox/y.upload" || objs[0].Size != 42 {
		t.Fatalf("%+v %v", objs, err)
	}
}

func TestInternalSignature(t *testing.T) {
	now := time.Now()
	ts := fmt.Sprint(now.Unix())
	body := []byte(`{"subject":"x"}`)
	secret := "0123456789abcdef0123"
	sig := SignInternal(secret, "t1", "u1", "docx", ts, body)
	if err := VerifyInternal(secret, "t1", "u1", "docx", ts, sig, body, now); err != nil {
		t.Fatal(err)
	}
	if VerifyInternal(secret, "t2", "u1", "docx", ts, sig, body, now) == nil {
		t.Fatal("signature must bind the tenant")
	}
	if VerifyInternal(secret, "t1", "u1", "docx", ts, sig, []byte(`{"subject":"y"}`), now) == nil {
		t.Fatal("signature must bind the body")
	}
	if VerifyInternal(secret, "t1", "u1", "docx", ts, sig, body, now.Add(10*time.Minute)) == nil {
		t.Fatal("stale signature accepted")
	}
}

func TestEmptyAndNearEmptyUploadsAreDeletedWithoutIngest(t *testing.T) {
	p, s, fw := newPipeline(t)
	ctx := context.Background()
	for i, data := range [][]byte{
		[]byte("Hola :) ok"), // fewer than 20 meaningful characters
		docx(t, " ", "\t"),   // blank Word document
		[]byte("%PDF-1.4\n%%EOF"),
	} {
		key := upload(t, s, uid(300+i), data)
		outs, err := p.Handle(ctx, S3EventFor("b", key, int64(len(data))))
		if err != nil || outs[0].Status != StatusRejectd || !emptyReasons[outs[0].Reason] {
			t.Fatalf("case %d: %+v %v", i, outs, err)
		}
		if _, err := s.Get(ctx, key, 10); err != blob.ErrNotFound {
			t.Fatalf("case %d: empty upload must be deleted immediately", i)
		}
		b, err := s.Get(ctx, StatusKey(tenant, uid(300+i)), 4096)
		var m StatusMarker
		if err != nil || json.Unmarshal(b, &m) != nil || m.HTTPStatus != 422 || m.Stage != "REJECTED" {
			t.Fatalf("case %d: status marker %s %v", i, b, err)
		}
	}
	if len(fw.calls) != 0 {
		t.Fatal("empty uploads must never be forwarded (no credit charged)")
	}
}
