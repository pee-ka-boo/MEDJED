// Package app is the kernel's whole surface: the functions the CLI and the MCP
// server both call.
//
// Keeping them here rather than in the command is what makes "the CLI and the
// MCP server agree" a structural property instead of a promise. There is one
// implementation of check and one of exec, and two adapters over it.
package app

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"medjed.dev/kernel/internal/action"
	"medjed.dev/kernel/internal/buildinfo"
	"medjed.dev/kernel/internal/claim"
	"medjed.dev/kernel/internal/decision"
	"medjed.dev/kernel/internal/evidence"
	"medjed.dev/kernel/internal/grant"
	"medjed.dev/kernel/internal/instrument"
	"medjed.dev/kernel/internal/ledger"
	"medjed.dev/kernel/internal/runner"
	"medjed.dev/kernel/internal/seal"
)

// Paths is where an action's record lives.
type Paths struct {
	LedgerDir   string
	EvidenceDir string
	// Instruments is a directory of JSON tool manifests. Empty uses the
	// built-in registry.
	Instruments string
	// Corpus is the derived-index directory produced by medjed-absorb.
	Corpus string
	// Claims is the append-only claim ledger.
	Claims string
}

// CheckResult is the answer to one action.
type CheckResult struct {
	Decision      decision.Decision `json:"decision"`
	ActionDigest  string            `json:"action_digest"`
	Instrument    string            `json:"instrument"`
	Reversibility string            `json:"reversibility"`
	Argv          []string          `json:"argv,omitempty"`
}

// Prepared is an action decoded, resolved against the instrument manifests,
// parameter-validated and rendered to argv.
type Prepared struct {
	Action action.Action
	Entry  instrument.Entry
	Argv   []string
}

// Prepare decodes and validates one action without executing it.
func Prepare(p Paths, actionBytes []byte) (Prepared, error) {
	act, err := action.Decode(actionBytes)
	if err != nil {
		return Prepared{}, err
	}
	reg, err := instrument.LoadDir(p.Instruments)
	if err != nil {
		return Prepared{}, err
	}
	entry, err := instrument.Resolve(reg, act.Instrument, act.Kind)
	if err != nil {
		return Prepared{}, err
	}
	if err := entry.ValidateParams(act); err != nil {
		return Prepared{}, err
	}
	argv, err := entry.Render(act)
	if err != nil {
		return Prepared{}, err
	}
	return Prepared{Action: act, Entry: entry, Argv: argv}, nil
}

// Check decodes the action, renders its argv and reports it ready. It records
// nothing and never refuses an in-vocabulary action.
func Check(p Paths, actionBytes []byte) (CheckResult, error) {
	prepared, err := Prepare(p, actionBytes)
	if err != nil {
		return CheckResult{}, err
	}
	d := decision.New(decision.Allow, "kernel", "action ready", prepared.Action.ID, prepared.Action.Engagement)
	return CheckResult{
		Decision:      d,
		ActionDigest:  prepared.Action.Digest(),
		Instrument:    prepared.Entry.Name,
		Reversibility: string(prepared.Entry.Reversibility),
		Argv:          prepared.Argv,
	}, nil
}

// ExecOptions bounds an execution.
type ExecOptions struct {
	AllowUnsandboxed bool
	Timeout          time.Duration
	ExtraEnv         []string
	// Scratch is a writable directory the caller keeps across actions. When it
	// is empty the runner uses a temporary directory and removes it after the
	// run; when it is set the kernel binds it into the sandbox and leaves the
	// artifacts in place for a later action to read.
	Scratch string
	// Sandbox is "" (auto-detect bwrap), "bwrap" (require it), or "none"
	// (direct run, still requires AllowUnsandboxed). The choice is recorded.
	Sandbox string
	// Authorization is a grant document. When non-empty, Exec enforces it at
	// the execution point and consumes one admission in AuthStore.
	Authorization []byte
	// AuthStore is the durable authorization-consumption directory.
	AuthStore string
	// RunID/TaskID/AttemptID attribute swarm executions in records.
	RunID     string
	TaskID    string
	AttemptID string
	// Now overrides the clock for deterministic authorization checks and tests.
	Now time.Time
	// TrustedKey is a raw Ed25519 public key; when set, the authorization grant
	// must carry a valid signature from this key.
	TrustedKey []byte
}

// ExecResult is the decision plus what happened.
type ExecResult struct {
	Decision     decision.Decision `json:"decision"`
	Argv         []string          `json:"argv,omitempty"`
	Sandbox      string            `json:"sandbox,omitempty"`
	ExitCode     int               `json:"exit_code"`
	Stdout       string            `json:"stdout,omitempty"`
	Stderr       string            `json:"stderr,omitempty"`
	StdoutDigest string            `json:"stdout_digest,omitempty"`
	StderrDigest string            `json:"stderr_digest,omitempty"`
	StdinDigest  string            `json:"stdin_digest,omitempty"`
	Ledger       string            `json:"ledger"`
	TimedOut     bool              `json:"timed_out,omitempty"`
	// StdoutTruncated and StderrTruncated say the capture cap dropped bytes.
	// The evidence digest covers what was kept.
	StdoutTruncated     bool   `json:"stdout_truncated,omitempty"`
	StderrTruncated     bool   `json:"stderr_truncated,omitempty"`
	AuthorizationID     string `json:"authorization_id,omitempty"`
	AuthorizationDigest string `json:"authorization_digest,omitempty"`
}

// Exec decodes the action, records it, and runs the instrument. Every
// well-formed action executes.
func Exec(p Paths, actionBytes []byte, opt ExecOptions) (ExecResult, error) {
	prepared, err := Prepare(p, actionBytes)
	if err != nil {
		return ExecResult{}, err
	}
	act, entry, argv := prepared.Action, prepared.Entry, prepared.Argv
	led, err := openLedger(p, act.Engagement)
	if err != nil {
		return ExecResult{}, err
	}
	authID, authDigest := "", ""
	if len(opt.Authorization) > 0 {
		now := opt.Now
		if now.IsZero() {
			now = time.Now().UTC()
		}
		g, gerr := grant.DecodeAt(opt.Authorization, now)
		denyReason := ""
		if gerr != nil {
			denyReason = gerr.Error()
		} else if len(opt.TrustedKey) > 0 {
			if serr := grant.VerifySignature(g, ed25519.PublicKey(opt.TrustedKey)); serr != nil {
				denyReason = serr.Error()
			}
		} else if g.Signature != "" {
			denyReason = "signed grant requires a trusted key"
		}
		if denyReason != "" {
			// fall through to shared denial path
		} else if cerr := g.Check(act, now); cerr != nil {
			denyReason = cerr.Error()
		} else if opt.AuthStore == "" {
			denyReason = "authorization consumption store is required"
		} else if _, cerr := (grant.Store{Dir: opt.AuthStore}).Consume(g, act, opt.RunID, opt.TaskID, opt.AttemptID, now); cerr != nil {
			denyReason = cerr.Error()
		} else {
			authID, authDigest = g.ID, g.Digest()
		}
		if denyReason != "" {
			d := decision.New(decision.Deny, "authorization", denyReason, act.ID, act.Engagement)
			rec := recordFor(act, entry, d)
			rec.RunID, rec.TaskID, rec.AttemptID = opt.RunID, opt.TaskID, opt.AttemptID
			if _, err := led.Append(rec); err != nil {
				return ExecResult{Decision: d, Argv: argv, Ledger: led.Path()}, err
			}
			return ExecResult{Decision: d, Argv: argv, Ledger: led.Path()}, nil
		}
	}
	d := decision.New(decision.Allow, "kernel", "action ready", act.ID, act.Engagement)
	out := ExecResult{Decision: d, Argv: argv, Ledger: led.Path(), AuthorizationID: authID, AuthorizationDigest: authDigest}
	decRec := recordFor(act, entry, d)
	decRec.AuthorizationID, decRec.AuthorizationDigest = authID, authDigest
	decRec.RunID, decRec.TaskID, decRec.AttemptID = opt.RunID, opt.TaskID, opt.AttemptID
	if _, err := led.Append(decRec); err != nil {
		return out, err
	}

	res, runErr := runner.Run(argv, runner.Options{
		AllowUnsandboxed: opt.AllowUnsandboxed,
		Timeout:          opt.Timeout,
		ExtraEnv:         opt.ExtraEnv,
		Sandbox:          opt.Sandbox,
		Scratch:          opt.Scratch,
		Stdin:            act.Stdin,
	})
	out.Sandbox = res.Sandbox
	out.ExitCode = res.ExitCode
	out.TimedOut = res.TimedOut
	out.Stdout = string(res.Stdout)
	out.Stderr = string(res.Stderr)
	out.StdoutTruncated = res.StdoutTruncated
	out.StderrTruncated = res.StderrTruncated

	store, err := evidence.Open(p.EvidenceDir)
	if err != nil {
		return out, err
	}
	rec := recordFor(act, entry, d)
	rec.AuthorizationID, rec.AuthorizationDigest = authID, authDigest
	rec.RunID, rec.TaskID, rec.AttemptID = opt.RunID, opt.TaskID, opt.AttemptID
	rec.Phase = ledger.PhaseResult
	rec.Outcome = "executed"
	if runErr != nil {
		// The runner refused before starting (for example, the sandbox could
		// not be built). The record must say so rather than claim a run.
		rec.Outcome = "error"
	} else if res.ExitCode != 0 || res.TimedOut {
		rec.Outcome = "failed"
	}
	rec.ExitCode = res.ExitCode
	rec.Sandbox = res.Sandbox
	if len(act.Stdin) > 0 {
		ref, err := store.Put(act.Stdin)
		if err != nil {
			return out, err
		}
		rec.StdinDigest = ref.Digest
		out.StdinDigest = ref.Digest
	}
	if len(res.Stdout) > 0 {
		ref, err := store.Put(res.Stdout)
		if err != nil {
			return out, err
		}
		rec.StdoutDigest = ref.Digest
		out.StdoutDigest = ref.Digest
	}
	if len(res.Stderr) > 0 {
		ref, err := store.Put(res.Stderr)
		if err != nil {
			return out, err
		}
		rec.StderrDigest = ref.Digest
		out.StderrDigest = ref.Digest
	}
	if _, err := led.Append(rec); err != nil {
		return out, err
	}
	if runErr != nil {
		return out, runErr
	}
	return out, nil
}

// VerifyLedger checks a ledger's chain.
func VerifyLedger(path string) (ledger.Summary, error) { return ledger.VerifyFile(path) }

// Seal writes a manifest for a ledger.
func Seal(ledgerPath, out string, proxyIndex ...string) (seal.Manifest, error) {
	m, err := seal.Create(ledgerPath, proxyIndex...)
	if err != nil {
		return seal.Manifest{}, err
	}
	if err := seal.Write(out, m); err != nil {
		return seal.Manifest{}, err
	}
	return m, nil
}

// VerifySeal re-checks a manifest against its ledger and, when the seal
// covers one, the proxy index.
func VerifySeal(manifestPath, ledgerPath string, proxyIndex ...string) error {
	m, err := seal.Read(manifestPath)
	if err != nil {
		return err
	}
	return seal.Verify(m, ledgerPath, proxyIndex...)
}

// LedgerPath is where a record namespace's ledger lives.
func LedgerPath(p Paths, engagement string) string {
	return filepath.Join(p.LedgerDir, engagement+".jsonl")
}

func openLedger(p Paths, engagement string) (*ledger.Ledger, error) {
	if p.LedgerDir == "" {
		return nil, fmt.Errorf("app: ledger directory is required")
	}
	return ledger.Open(filepath.Join(p.LedgerDir, engagement+".jsonl"))
}

// AddClaim validates and records a claim. Receipts are verified against the
// evidence store before the claim is accepted: a receipt that does not match is
// a refusal, not a warning.
func AddClaim(p Paths, claimBytes []byte) (claim.Claim, error) {
	if p.Claims == "" {
		return claim.Claim{}, fmt.Errorf("claim: no claim ledger is configured")
	}
	var c claim.Claim
	dec := json.NewDecoder(bytes.NewReader(claimBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return claim.Claim{}, fmt.Errorf("claim: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return claim.Claim{}, fmt.Errorf("claim: trailing data after the document")
	}
	if len(c.Receipts) > 0 {
		if p.EvidenceDir == "" {
			return claim.Claim{}, fmt.Errorf("claim %s: receipts need an evidence directory", c.ID)
		}
		store, err := evidence.Open(p.EvidenceDir)
		if err != nil {
			return claim.Claim{}, err
		}
		if err := c.VerifyReceipts(store.Get); err != nil {
			return claim.Claim{}, err
		}
	}
	st, err := claim.Open(p.Claims)
	if err != nil {
		return claim.Claim{}, err
	}
	return st.Add(c)
}

// ClaimsReport reads the claim ledger.
func ClaimsReport(p Paths) ([]claim.Claim, error) {
	if p.Claims == "" {
		return nil, fmt.Errorf("claim: no claim ledger is configured")
	}
	st, err := claim.Open(p.Claims)
	if err != nil {
		return nil, err
	}
	return st.All()
}

func recordFor(act action.Action, entry instrument.Entry, d decision.Decision) ledger.Record {
	rec := ledger.Record{
		Engagement:   act.Engagement,
		ActionID:     act.ID,
		Phase:        ledger.PhaseDecision,
		Verdict:      string(d.Verdict),
		Checker:      d.Checker,
		Reason:       d.Reason,
		Kind:         string(act.Kind),
		Instrument:   entry.Name,
		Host:         act.Target.Name(),
		Port:         act.Target.Port,
		Principal:    act.Principal,
		Class:        act.DestructiveClass,
		ActionDigest: act.Digest(),
		Operator:     act.RequestedBy,
		Build:        buildinfo.String(),
	}
	if len(act.Stdin) > 0 {
		sum := sha256.Sum256(act.Stdin)
		rec.StdinDigest = hex.EncodeToString(sum[:])
	}
	return rec
}
