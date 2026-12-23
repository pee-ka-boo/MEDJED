// Package evidence stores captured bytes by digest.
//
// Evidence is content-addressed so a record can name exactly the bytes it is
// talking about. Nothing here interprets the content: a request, a response, a
// screenshot and a JSON dump are all opaque blobs with a digest and a size.
// That is the point — the store must not be able to lie about what was seen.
package evidence

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// Ref names one stored blob.
type Ref struct {
	Digest string `json:"digest"`
	Size   int    `json:"size"`
	Path   string `json:"path"`
}

// Store is a content-addressed directory.
type Store struct{ root string }

// Open prepares a store root.
func Open(root string) (*Store, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("evidence: %w", err)
	}
	return &Store{root: root}, nil
}

// Put stores b and returns its reference. Storing the same bytes twice is
// idempotent, which is what makes re-running a capture safe.
func (s *Store) Put(b []byte) (Ref, error) {
	sum := sha256.Sum256(b)
	digest := hex.EncodeToString(sum[:])
	dir, err := s.shard(digest, true)
	if err != nil {
		return Ref{}, err
	}
	defer dir.Close()
	path := filepath.Join(s.root, digest[:2], digest)
	if _, err := dir.Lstat(digest); err == nil {
		if _, err := s.Get(digest); err != nil {
			return Ref{}, err
		}
		return Ref{Digest: digest, Size: len(b), Path: path}, nil
	} else if !os.IsNotExist(err) {
		return Ref{}, fmt.Errorf("evidence: %w", err)
	}
	name := ".tmp-" + rand.Text()
	tmp, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Ref{}, fmt.Errorf("evidence: %w", err)
	}
	defer dir.Remove(name)
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return Ref{}, fmt.Errorf("evidence: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return Ref{}, fmt.Errorf("evidence: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return Ref{}, fmt.Errorf("evidence: %w", err)
	}
	// A concurrent writer may have published first. Never replace its bytes.
	if err := dir.Link(name, digest); err != nil {
		if !os.IsExist(err) {
			return Ref{}, fmt.Errorf("evidence: %w", err)
		}
		if _, err := s.Get(digest); err != nil {
			return Ref{}, err
		}
	}
	return Ref{Digest: digest, Size: len(b), Path: path}, nil
}

// Pin the shard while operating on its contents. The configured store root
// is trusted. Shard names and blobs must never redirect outside that root.
func (s *Store) shard(digest string, create bool) (*os.Root, error) {
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil, fmt.Errorf("evidence: %w", err)
	}
	defer root.Close()
	name := digest[:2]
	if create {
		if err := root.Mkdir(name, 0o700); err != nil && !os.IsExist(err) {
			return nil, fmt.Errorf("evidence: %w", err)
		}
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("evidence: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("evidence: invalid storage directory")
	}
	return root.OpenRoot(name)
}

// Get reads a blob back and re-checks its digest, so a corrupted store is
// detected on read rather than trusted.
func (s *Store) Get(digest string) ([]byte, error) {
	if len(digest) != 64 {
		return nil, fmt.Errorf("evidence: %q is not a sha256 digest", digest)
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return nil, fmt.Errorf("evidence: invalid digest")
	}
	dir, err := s.shard(digest, false)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	f, err := dir.OpenFile(digest, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("evidence: %w", err)
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !current.Mode().IsRegular() {
		return nil, fmt.Errorf("evidence: expected a regular file")
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("evidence: %w", err)
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, fmt.Errorf("evidence: %s does not match its digest", digest)
	}
	return b, nil
}
