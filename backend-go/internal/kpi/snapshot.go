package kpi

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"time"
)

// SnapshotTTL is how long a stored report is served before it is recomputed.
// Every user of a tenant shares one snapshot, so dashboard traffic costs one
// small read per view and at most one aggregation per tenant per TTL.
const SnapshotTTL = 5 * time.Minute

// MinRefreshInterval bounds manual refreshes ("Actualizar") per tenant.
const MinRefreshInterval = 30 * time.Second

// Encode serializes a report as gzip-compressed JSON. The report repeats the
// same keys hundreds of times, so it compresses roughly tenfold: fewer write
// units when it is stored and fewer read units on every dashboard view.
func Encode(r Report) ([]byte, error) {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err := json.NewEncoder(zw).Encode(r); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Decode reverses Encode.
func Decode(b []byte) (Report, error) {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return Report{}, err
	}
	defer zr.Close()
	var r Report
	if err := json.NewDecoder(io.LimitReader(zr, 8<<20)).Decode(&r); err != nil {
		return Report{}, err
	}
	return r, nil
}

// Fresh reports whether a snapshot generated at g can still be served at now.
func Fresh(g, now time.Time) bool { return now.Sub(g) < SnapshotTTL && !g.After(now.Add(time.Minute)) }
