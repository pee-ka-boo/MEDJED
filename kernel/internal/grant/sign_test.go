package grant

import (
	"strings"
	"testing"
	"time"
)

func TestSignAndVerifyGrant(t *testing.T) {
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	priv, pub, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	g := baseGrant(now)
	signed, err := SignGrant(g, priv)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if signed.Signer != KeyID(pub) || signed.Signature == "" {
		t.Fatalf("signed grant missing signer/signature: %+v", signed)
	}
	if err := VerifySignature(signed, pub); err != nil {
		t.Fatalf("verify: %v", err)
	}
	// Digest must not depend on the signature value itself.
	signed2 := signed
	signed2.Signature = strings.Repeat("A", 88)
	if signed.Digest() != signed2.Digest() {
		t.Fatal("grant digest must exclude signature bytes")
	}
	// Tampering any signed field must fail.
	tampered := signed
	tampered.MaxActions += 1
	if err := VerifySignature(tampered, pub); err == nil {
		t.Fatal("tampered grant must fail signature verification")
	}
	// Wrong key fails.
	_, otherPub, _ := GenerateKey()
	if err := VerifySignature(signed, otherPub); err == nil {
		t.Fatal("wrong public key must fail verification")
	}
	// Unsigned grant fails.
	if err := VerifySignature(g, pub); err == nil {
		t.Fatal("unsigned grant must fail verification")
	}
	// Key text round trip.
	privText, _ := EncodePrivateKey(priv)
	pubText, _ := EncodePublicKey(pub)
	priv2, err := ParsePrivateKey([]byte(privText))
	if err != nil || len(priv2) != 64 {
		t.Fatalf("parse private key: %v", err)
	}
	pub2, err := ParsePublicKey([]byte(pubText))
	if err != nil || KeyID(pub2) != KeyID(pub) {
		t.Fatalf("parse public key: %v", err)
	}
	// DecodeForSign round trip and unknown field refusal.
	raw := []byte(`{"version":"1","authorization_id":"grant-01","engagement":"eng-1","issued_by":"op","issued_at":"2030-01-01T09:59:00Z","expires_at":"2030-01-01T11:00:00Z","plan_digest":"` + strings.Repeat("a", 64) + `","allowed_kinds":["probe"],"allowed_instruments":["recon-read"],"targets":[{"host":"a.test"}],"max_actions":1}`)
	if _, err := DecodeForSign(raw); err != nil {
		t.Fatalf("DecodeForSign: %v", err)
	}
	if _, err := DecodeForSign([]byte(strings.Replace(string(raw), `"max_actions":1`, `"max_actions":1,"unknown":true`, 1))); err == nil {
		t.Fatal("unknown field must be refused")
	}
}
