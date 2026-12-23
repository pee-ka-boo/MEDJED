# MEDJED artifact envelope (`medjed-artifact-envelope/v1`)

A small, identifiable authenticated-encryption format for content written to
assessed systems by an authorized engagement. It protects integrity and
confidentiality of inert test artifacts; it is **not** an evasion, packaging or
defense-suppression format.

## Format

```json
{
  "v": 1,
  "format": "medjed-artifact-envelope/v1",
  "alg": "AES-256-GCM",
  "key_id": "k-1a2b3c4d",
  "nonce": "<base64 12-byte random nonce>",
  "ciphertext": "<base64>",
  "tag": "<base64 16-byte GCM tag>"
}
```

- Keys: random 32-byte per-engagement keys in a local vault (directory `0700`,
  key files `0600`); one key per slot/rotation; never stored with ciphertext.
- AAD: `medjed-artifact-envelope/v1|<key_id>|v1`.
- Plaintext: JSON `medjed-artifact-payload/v1` containing encrypted metadata
  (`engagement`, `target`, `action_id`, `purpose`, `content_type`, `created_at`,
  `key_id`, `key_fingerprint`, `plaintext_sha256`, `plaintext_size`, `note`) and
  `content_b64`.
- Nonces are random 96-bit values, unique per encryption under a key; never
  reuse a nonce.
- `open` verifies the GCM tag, schema, key binding, plaintext SHA-256/size, and
  optionally asserts engagement/target/action. Audit entries record metadata and
  hashes only, never plaintext or key material.

## Governance

- A dedicated **local-only artifact-crypto group** owns key generation, sealing,
  opening and audit; it never sends target traffic. It hands sealed blobs plus
  `key_id`, hashes and cleanup notes to the write owner, who executes the typed
  action.
- Prefer not to store evidence on assessed systems; if content must be written,
  minimize it, plan cleanup before writing, and keep the envelope identifiable.
- Prohibit target-side decryptors, remote key retrieval, plaintext fallback
  paths, obfuscation or mechanisms that suppress defensive visibility.
- Local `0600` files do not protect against a compromised same-account process
  or privileged local attacker; use separate custody/audit review for
  high-assurance evidence. Lost keys mean unrecoverable ciphertext.
- An embedded SHA-256 is an integrity check, not independent proof of
  authorship; maintain an external evidence inventory/retention policy.
