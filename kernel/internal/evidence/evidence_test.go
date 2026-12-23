package evidence_test

import (
	"os"
	"path/filepath"
	"testing"

	"medjed.dev/kernel/internal/evidence"
)

func TestPutAndGetRoundTrip(t *testing.T) {
	s, err := evidence.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ref, err := s.Put([]byte("GET / HTTP/1.1\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ref.Digest) != 64 || ref.Size == 0 {
		t.Fatalf("ref = %+v", ref)
	}
	got, err := s.Get(ref.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "GET / HTTP/1.1\r\n\r\n" {
		t.Fatalf("round trip lost bytes: %q", got)
	}
}

func TestPutIsIdempotent(t *testing.T) {
	s, err := evidence.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Put([]byte("same"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Put([]byte("same"))
	if err != nil {
		t.Fatal(err)
	}
	if a.Digest != b.Digest || a.Path != b.Path {
		t.Fatalf("storing the same bytes twice must be idempotent: %+v vs %+v", a, b)
	}
}

func TestGetDetectsTampering(t *testing.T) {
	root := t.TempDir()
	s, err := evidence.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := s.Put([]byte("original"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ref.Path, []byte("tampered"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ref.Digest); err == nil {
		t.Fatal("a blob that no longer matches its digest must be refused")
	}
}

func TestGetRefusesNonDigestKeys(t *testing.T) {
	s, err := evidence.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", "abc", "../../etc/passwd", filepath.Join("a", "b")} {
		if _, err := s.Get(key); err == nil {
			t.Errorf("key %q must be refused", key)
		}
	}
}

func TestDistinctContentGetsDistinctPaths(t *testing.T) {
	s, err := evidence.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Put([]byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Put([]byte("two"))
	if err != nil {
		t.Fatal(err)
	}
	if a.Path == b.Path {
		t.Fatal("different content must not share a path")
	}
}

func TestPutRejectsDamagedOrLinkedBlob(t *testing.T) {
	for _, linked := range []bool{false, true} {
		root := t.TempDir()
		s, err := evidence.Open(root)
		if err != nil {
			t.Fatal(err)
		}
		data := []byte("original")
		ref, err := s.Put(data)
		if err != nil {
			t.Fatal(err)
		}
		if linked {
			outside := filepath.Join(t.TempDir(), "other")
			if err := os.WriteFile(outside, data, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(ref.Path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, ref.Path); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(ref.Path, []byte("modified"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Put(data); err == nil {
			t.Errorf("accepted invalid existing blob (linked=%t)", linked)
		}
		if _, err := s.Get(ref.Digest); err == nil {
			t.Errorf("read invalid existing blob (linked=%t)", linked)
		}
	}
}

func TestLinkedShardIsRefused(t *testing.T) {
	root := t.TempDir()
	s, err := evidence.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("fixture")
	ref, err := s.Put(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(ref.Path)
	other := filepath.Join(t.TempDir(), "copy")
	if err := os.Rename(dir, other); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(data); err == nil {
		t.Fatal("accepted linked shard")
	}
	if _, err := s.Get(ref.Digest); err == nil {
		t.Fatal("read linked shard")
	}
}

func TestConcurrentPublication(t *testing.T) {
	root := t.TempDir()
	s, err := evidence.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	const writers = 16
	done := make(chan error, writers)
	data := []byte("concurrent fixture")
	for range writers {
		go func() {
			ref, err := s.Put(data)
			if err == nil {
				_, err = s.Get(ref.Digest)
			}
			done <- err
		}()
	}
	for range writers {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	files, err := filepath.Glob(filepath.Join(root, "*", "*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one blob, got %d (%v)", len(files), err)
	}
	info, err := os.Stat(files[0])
	if err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatal("blob must be private")
	}
}
