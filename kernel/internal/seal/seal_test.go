package seal_test

import (
	"os"
	"path/filepath"
	"testing"

	"medjed.dev/kernel/internal/ledger"
	"medjed.dev/kernel/internal/seal"
)

func makeLedger(t *testing.T, n int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engagement.jsonl")
	l, err := ledger.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if _, err := l.Append(ledger.Record{
			Engagement: "acme-q4", ActionID: "act", Phase: ledger.PhaseDecision,
			Verdict: "allow", Build: "test",
		}); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestCreateAndVerify(t *testing.T) {
	path := makeLedger(t, 3)
	m, err := seal.Create(path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if m.Records != 3 || m.Digest == "" || m.LastHash == "" {
		t.Fatalf("manifest = %+v", m)
	}
	if err := seal.Verify(m, path); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestVerifyDetectsTamperedBytes(t *testing.T) {
	path := makeLedger(t, 2)
	m, err := seal.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, []byte("\n")...)
	if err := os.WriteFile(path, b, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := seal.Verify(m, path); err == nil {
		t.Fatal("a byte change must fail the seal")
	}
}

func TestVerifyDetectsAnAppendAfterSealing(t *testing.T) {
	path := makeLedger(t, 2)
	m, err := seal.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	l, err := ledger.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append(ledger.Record{Engagement: "acme-q4", Phase: ledger.PhaseResult, Build: "test"}); err != nil {
		t.Fatal(err)
	}
	if err := seal.Verify(m, path); err == nil {
		t.Fatal("a ledger appended to after sealing must fail")
	}
}

func TestVerifyDetectsEditedMetadata(t *testing.T) {
	path := makeLedger(t, 2)
	m, err := seal.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	forged := m
	forged.Engagement = "someone-else"
	if err := seal.Verify(forged, path); err == nil {
		t.Fatal("an edited engagement must fail verification")
	}
}

func TestWriteAndReadRoundTrip(t *testing.T) {
	path := makeLedger(t, 1)
	m, err := seal.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "seal.json")
	if err := seal.Write(out, m); err != nil {
		t.Fatal(err)
	}
	got, err := seal.Read(out)
	if err != nil {
		t.Fatal(err)
	}
	if got.Digest != m.Digest || got.Engagement != m.Engagement {
		t.Fatalf("round trip lost fields: %+v", got)
	}
}

func TestCreateRefusesABrokenLedger(t *testing.T) {
	path := makeLedger(t, 2)
	if err := os.WriteFile(path, []byte(`{"seq":2,"hash":"nope"}`+"\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := seal.Create(path); err == nil {
		t.Fatal("sealing a broken chain must fail")
	}
}

func TestCreateRefusesAMissingLedger(t *testing.T) {
	if _, err := seal.Create(filepath.Join(t.TempDir(), "absent.jsonl")); err == nil {
		t.Fatal("sealing a missing ledger must fail")
	}
}
