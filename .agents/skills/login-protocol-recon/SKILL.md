---
name: login-protocol-recon
description: Pre-credential recon of a web login endpoint before any password attempt is spent — error-code taxonomy, captcha lifecycle, session binding, and lockout-counter semantics, measured with a dummy account and deliberately-wrong captchas. Costs at most one password evaluation per device and converts every later credential campaign from guesswork into measured protocol facts.
---

# Login-protocol recon

Before running a credential campaign against a login endpoint, spend ~8
requests with a nonexistent dummy account and learn four facts. Every one of
them changes the campaign's economics; none of them requires a single real
password attempt to be consumed blindly.

## The four questions

**Q1 — captcha lifecycle.** Fetch the captcha image twice on one session,
byte-compare. Then deliberately submit a garbage captcha ("zz9q") and fetch
again on the same session.
- per-GET regeneration → only the top-1 guess per fetch matters; ranked
  candidate lists do not transfer across fetches
- session-pinned image → multi-candidate walks become possible

**Q2 — the real capmiss marker.** Do not guess the error text. Read the
response body of the garbage submit. Record the exact marker verbatim
(the body text rarely matches the form field names; a classifier written
from field names alone will misfile every captcha miss as a password
miss and corrupt both the benchmark and the lockout accounting).

**Q3 — session reuse.** Does a second submit on the same session ever reach
a password verdict? (Record the answer: if same-session submits only ever
return the captcha marker, a fresh session per attempt is mandatory.)

**Q4 — lockout counter semantics.** What counts toward the lock?
- captcha failures only → captcha retries are free; expected submits per
  password verdict is the only cost term (record the longest observed
  captcha-failure run that draws no penalty to confirm the semantics)
- password evaluations → window discipline is per verdict, not per request
- shared counters across devices behind one egress IP → run one worker,
  not N (record whether a verdict on one device shifts the counter seen
  from another; if it does, the counter is shared and one worker is
  mandatory)

## Error-code splitting

One error code can carry two verdicts. When an "attacked" or source-flag
note rides on a password-verdict code:
- with a password-evaluated marker alongside → the password WAS
  evaluated; this is a password miss under an IP flag, not a lock
- without one → pure source-IP lock; the password was never evaluated

Classify on the full response shape, ordered: session errors → captcha
markers → success markers → password-evaluated markers → pure lock. Never
let the "attacked" note outrank the password verdict it rides on.

## Output

A protocol card for the endpoint: captcha regeneration semantics, the
exact capmiss marker, session-reuse verdict, lock counter scope (captcha /
password / shared), and the error-code split table. The campaign worker
consumes it directly; the live solver benchmark
(`(password verdicts) / (all submits)`) falls out of the verdict log for
free.

## Boundary

Dummy account only; at most one password evaluation per device; every
request through the engagement's egress lane; responses sealed as evidence.
This skill measures the lock, it does not pick it.
