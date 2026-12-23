// Package store implements the strictly append-only 39-table store (SQLite/Postgres parity, D-07, D-18),
// content-addressed blob storage (F-25), and D-10f dynamic data-class lattice derivation.
package store

import (
	"crypto/rand"
	"fmt"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
)

// DataClass represents the unidirectional sensitivity lattice: shareable < redacted < local-only (D-10f).
type DataClass string

const (
	ClassShareable DataClass = "shareable"
	ClassRedacted  DataClass = "redacted"
	ClassLocalOnly DataClass = "local-only"
)

// Valid reports whether c is one of the three canonical data classes.
func (c DataClass) Valid() bool {
	return c == ClassShareable || c == ClassRedacted || c == ClassLocalOnly
}

// Rank orders sensitivity strictly: shareable(1) < redacted(2) < local-only(3).
func (c DataClass) Rank() int {
	switch c {
	case ClassShareable:
		return 1
	case ClassRedacted:
		return 2
	case ClassLocalOnly:
		return 3
	default:
		return 99 // unknown fails closed to strictest rank
	}
}

// MaxClass returns the strictest DataClass among classes (defaults to ClassLocalOnly if empty — fail closed).
func MaxClass(classes ...DataClass) DataClass {
	if len(classes) == 0 {
		return ClassLocalOnly
	}
	best := classes[0]
	for _, c := range classes[1:] {
		if !c.Valid() {
			return ClassLocalOnly
		}
		if c.Rank() > best.Rank() {
			best = c
		}
	}
	if !best.Valid() {
		return ClassLocalOnly
	}
	return best
}

var (
	ulidMu      sync.Mutex
	ulidEntropy = ulid.Monotonic(rand.Reader, 0)
)

// NewULID generates a cryptographically random, monotonically sortable ULID string.
func NewULID() string {
	ulidMu.Lock()
	defer ulidMu.Unlock()
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), ulidEntropy)
	if err != nil {
		// Fallback to non-monotonic crypto entropy if monotonic counter overflows in same ms.
		id = ulid.MustNew(ulid.Timestamp(time.Now().UTC()), rand.Reader)
	}
	return id.String()
}

// NowRFC3339 returns the current UTC timestamp formatted consistently for SQLite & Postgres TEXT timestamps.
func NowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func validateDataClass(c DataClass) error {
	if !c.Valid() {
		return fmt.Errorf("invalid data_class %q", c)
	}
	return nil
}
