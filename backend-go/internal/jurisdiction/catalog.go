package jurisdiction

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"sync"
)

// DefaultPackID is the pack every tenant runs on today.
const DefaultPackID = "CO-LEGAL-001"

//go:embed packs/*.json
var packFiles embed.FS

// Catalog is the validated set of packs, approved first.
type Catalog struct {
	Packs []Pack `json:"packs"`
}

// Parse decodes one pack strictly: unknown fields are an error, so a typo in a
// contributed pack cannot silently drop a rule.
func Parse(b []byte) (Pack, error) {
	var p Pack
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Pack{}, err
	}
	return p, nil
}

// LoadFS reads and validates every packs/*.json file of fsys.
func LoadFS(fsys fs.FS) (Catalog, error) {
	names, err := fs.Glob(fsys, "packs/*.json")
	if err != nil {
		return Catalog{}, err
	}
	var c Catalog
	var errs []error
	ids, approvedByCountry := map[string]bool{}, map[string]string{}
	for _, name := range names {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return Catalog{}, err
		}
		p, err := Parse(b)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", path.Base(name), err))
			continue
		}
		if err := p.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s (%s): %w", path.Base(name), p.PackID, err))
			continue
		}
		if ids[p.PackID] {
			errs = append(errs, fmt.Errorf("%s: duplicate pack_id %s", path.Base(name), p.PackID))
			continue
		}
		ids[p.PackID] = true
		if p.Status == StatusApproved {
			if other, ok := approvedByCountry[p.Country]; ok {
				errs = append(errs, fmt.Errorf("%s and %s are both approved for %s: retire one first", other, p.PackID, p.Country))
			}
			approvedByCountry[p.Country] = p.PackID
		}
		c.Packs = append(c.Packs, p)
	}
	rank := map[Status]int{StatusApproved: 0, StatusUnderReview: 1, StatusDraft: 2}
	sort.SliceStable(c.Packs, func(i, j int) bool {
		if rank[c.Packs[i].Status] != rank[c.Packs[j].Status] {
			return rank[c.Packs[i].Status] < rank[c.Packs[j].Status]
		}
		return c.Packs[i].PackID < c.Packs[j].PackID
	})
	if d, ok := c.Get(DefaultPackID); !ok || d.Status != StatusApproved {
		errs = append(errs, fmt.Errorf("default pack %s must exist and be approved", DefaultPackID))
	}
	return c, errors.Join(errs...)
}

// Get returns a pack by id.
func (c Catalog) Get(id string) (Pack, bool) {
	for _, p := range c.Packs {
		if p.PackID == id {
			return p, true
		}
	}
	return Pack{}, false
}

var (
	once    sync.Once
	builtin Catalog
	loadErr error
)

// Builtin returns the embedded catalog. It panics if an embedded pack is
// invalid: that can only ship by skipping the test suite, and a wrong legal
// term must never reach the deadline engine silently.
func Builtin() Catalog {
	once.Do(func() { builtin, loadErr = LoadFS(packFiles) })
	if loadErr != nil {
		panic("jurisdiction: invalid embedded catalog: " + loadErr.Error())
	}
	return builtin
}

// Default returns the approved default pack (CO-LEGAL-001).
func Default() Pack {
	p, _ := Builtin().Get(DefaultPackID)
	return p
}
