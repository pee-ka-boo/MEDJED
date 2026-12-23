package grant

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// SignerPrefix identifies an Ed25519 signer fingerprint.
const SignerPrefix = "ed25519:"

// GenerateKey makes an Ed25519 key pair for grant signing.
func GenerateKey() (ed25519.PrivateKey, ed25519.PublicKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("grant: keygen: %w", err)
	}
	return priv, pub, nil
}

// KeyID is the stable signer identity stored in a signed grant.
func KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return SignerPrefix + hex.EncodeToString(sum[:])
}

// EncodePrivateKey serializes an Ed25519 seed as base64 text.
func EncodePrivateKey(priv ed25519.PrivateKey) (string, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return "", fmt.Errorf("grant: invalid private key length")
	}
	return base64.StdEncoding.EncodeToString(priv.Seed()) + "\n", nil
}

// EncodePublicKey serializes an Ed25519 public key as base64 text.
func EncodePublicKey(pub ed25519.PublicKey) (string, error) {
	if len(pub) != ed25519.PublicKeySize {
		return "", fmt.Errorf("grant: invalid public key length")
	}
	return base64.StdEncoding.EncodeToString(pub) + "\n", nil
}

// ParsePrivateKey reads a base64 seed (32 bytes) or full 64-byte key.
func ParsePrivateKey(b []byte) (ed25519.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, fmt.Errorf("grant: parse private key: %w", err)
	}
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(append([]byte(nil), raw...)), nil
	default:
		return nil, fmt.Errorf("grant: private key has %d bytes, want 32 or 64", len(raw))
	}
}

// ParsePublicKey reads a base64 32-byte Ed25519 public key.
func ParsePublicKey(b []byte) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, fmt.Errorf("grant: parse public key: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("grant: public key has %d bytes, want %d", len(raw), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}

// CanonicalBytes is the deterministic signing payload (signature excluded).
func (g Grant) CanonicalBytes() ([]byte, error) {
	c := g
	c.Signature = ""
	return json.Marshal(c)
}

// DecodeForSign parses and shape-validates a grant for signing without
// requiring its window to be current.
func DecodeForSign(b []byte) (Grant, error) {
	var g Grant
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&g); err != nil {
		return Grant{}, fmt.Errorf("grant: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Grant{}, fmt.Errorf("grant: trailing data after the document")
	}
	c := g
	c.Signature = ""
	if c.IssuedAt.IsZero() {
		return Grant{}, fmt.Errorf("grant %s: issued_at is required", c.ID)
	}
	if err := c.Validate(c.IssuedAt); err != nil {
		return Grant{}, err
	}
	return g, nil
}

// SignGrant returns a copy signed by priv. The signer identity is derived from
// the public key; the previous signature is replaced.
func SignGrant(g Grant, priv ed25519.PrivateKey) (Grant, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return Grant{}, fmt.Errorf("grant: invalid private key")
	}
	c := g
	c.Signature = ""
	c.Signer = ""
	if err := c.Validate(c.IssuedAt); err != nil {
		return Grant{}, err
	}
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return Grant{}, fmt.Errorf("grant: invalid public key")
	}
	c.Signer = KeyID(pub)
	payload, err := c.CanonicalBytes()
	if err != nil {
		return Grant{}, fmt.Errorf("grant: %w", err)
	}
	c.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, payload))
	return c, nil
}

// VerifySignature checks the Ed25519 signature and signer identity.
func VerifySignature(g Grant, pub ed25519.PublicKey) error {
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("grant: invalid trusted public key")
	}
	if strings.TrimSpace(g.Signature) == "" {
		return fmt.Errorf("grant %s is not signed", g.ID)
	}
	if g.Signer != "" && g.Signer != KeyID(pub) {
		return fmt.Errorf("grant %s signer %q does not match trusted key %q", g.ID, g.Signer, KeyID(pub))
	}
	sig, err := base64.StdEncoding.DecodeString(g.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("grant %s: malformed signature", g.ID)
	}
	payload, err := g.CanonicalBytes()
	if err != nil {
		return fmt.Errorf("grant: %w", err)
	}
	if !ed25519.Verify(pub, payload, sig) {
		return fmt.Errorf("grant %s: signature verification failed", g.ID)
	}
	return nil
}

func validateSignatureShape(g Grant) error {
	if g.Signer != "" && !strings.HasPrefix(g.Signer, SignerPrefix) {
		return fmt.Errorf("grant %s: signer must start with %s", g.ID, SignerPrefix)
	}
	if g.Signature != "" {
		sig, err := base64.StdEncoding.DecodeString(g.Signature)
		if err != nil || len(sig) != ed25519.SignatureSize {
			return fmt.Errorf("grant %s: malformed signature", g.ID)
		}
	}
	return nil
}

var _ = time.Now
