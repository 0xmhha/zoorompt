package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/0xmhha/zoorompt/internal/osx"
)

var (
	// ErrInvalidBlobHash is returned when a blob hash is not a lowercase 64-char SHA-256 hex digest.
	ErrInvalidBlobHash = errors.New("invalid sha256 blob hash")
	// ErrBlobNotFound is returned when a requested blob does not exist in CAS storage.
	ErrBlobNotFound = errors.New("blob not found")
	// ErrBlobCorrupted is returned when a stored blob's contents do not match its SHA-256 filename.
	ErrBlobCorrupted = errors.New("blob content hash mismatch (corrupted or tampered)")
)

// BlobStore manages atomic content-addressed blobs under <root>/<first2hex>/<sha256> (F-25, 02-design.md §11).
type BlobStore struct {
	root string
}

// NewBlobStore initializes a BlobStore rooted at dir (created with mode 0700).
func NewBlobStore(dir string) (*BlobStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	return &BlobStore{root: dir}, nil
}

// HashBytes returns the canonical lowercase SHA-256 hex digest of data.
func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ValidateHash verifies h is a strict 64-char lowercase hexadecimal SHA-256 string (blocks traversal, N-12).
func ValidateHash(h string) error {
	if len(h) != 64 {
		return fmt.Errorf("%w: length %d", ErrInvalidBlobHash, len(h))
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return fmt.Errorf("%w: non-hex char at %d", ErrInvalidBlobHash, i)
		}
	}
	return nil
}

// NormalizeBlobHash strips an optional "sha256:" prefix (used on plugin JSON-RPC wires per
// 04-plugin-api.md) and validates that the remainder is a bare 64-char lowercase hex SHA-256 hash.
func NormalizeBlobHash(raw string) (string, error) {
	h := strings.TrimPrefix(raw, "sha256:")
	if err := ValidateHash(h); err != nil {
		return "", err
	}
	return h, nil
}

func (b *BlobStore) pathFor(hash string) (string, error) {
	if err := ValidateHash(hash); err != nil {
		return "", err
	}
	return filepath.Join(b.root, hash[:2], hash), nil
}

// Put stores data atomically by SHA-256 content hash. If the identical blob already exists,
// written is false and no duplicate copy is written (F-25).
func (b *BlobStore) Put(data []byte) (hash string, written bool, err error) {
	hash = HashBytes(data)
	p, err := b.pathFor(hash)
	if err != nil {
		return "", false, err
	}
	if _, statErr := os.Stat(p); statErr == nil {
		return hash, false, nil
	}
	if err := osx.WriteFileAtomic0600(p, data); err != nil {
		return "", false, err
	}
	return hash, true, nil
}

// Get reads the blob for hash and verifies its SHA-256 digest matches before returning.
func (b *BlobStore) Get(hash string) ([]byte, error) {
	p, err := b.pathFor(hash)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrBlobNotFound, hash)
		}
		return nil, err
	}
	if got := HashBytes(data); got != hash {
		return nil, fmt.Errorf("%w: expected %s got %s", ErrBlobCorrupted, hash, got)
	}
	return data, nil
}

// Exists reports whether hash exists on disk.
func (b *BlobStore) Exists(hash string) bool {
	p, err := b.pathFor(hash)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}
