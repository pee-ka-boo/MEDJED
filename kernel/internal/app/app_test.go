package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"medjed.dev/kernel/internal/action"
	"medjed.dev/kernel/internal/app"
	"medjed.dev/kernel/internal/claim"
	"medjed.dev/kernel/internal/evidence"
	"medjed.dev/kernel/internal/instrument"
	"medjed.dev/kernel/internal/ledger"
	"medjed.dev/kernel/internal/testutil"
)

func TestMain(m *testing.M) {
	instrument.Registry["test-echo"] = instrument.Entry{
		Name: "test-echo", Kinds: []action.Kind{action.KindProbe}, Reversibility: instrument.Read,
		Params: map[string]instrument.Param{"msg": {Kind: instrument.ParamString, MaxLen: 32}},
		Render: func(a action.Action) ([]string, error) {
			return []string{"/bin/echo", instrument.String(a, "msg", "ok")}, nil
		},
	}
	instrument.Registry["test-exploit"] = instrument.Entry{
		Name: "test-exploit", Kinds: []action.Kind{action.KindExploit}, Reversibility: instrument.Write,
		Params: map[string]instrument.Param{},
		Render: func(action.Action) ([]string, error) {
			return []string{"/bin/echo", "exploited"}, nil
		},
	}
	instrument.Registry["test-cat"] = instrument.Entry{
		Name: "test-cat", Kinds: []action.Kind{action.KindProbe, action.KindExploit}, Reversibility: instrument.Read,
		Params: map[string]instrument.Param{},
		Render: func(action.Action) ([]string, error) {
			return []string{"/bin/cat"}, nil
		},
	}
	os.Exit(m.Run())
}

func setup(t *testing.T, mutate ...func(*action.Action)) (app.Paths, []byte) {
	t.Helper()
	dir := t.TempDir()
	p := app.Paths{
		LedgerDir:   filepath.Join(dir, "ledger"),
		EvidenceDir: filepath.Join(dir, "evidence"),
		Claims:      filepath.Join(dir, "claims.jsonl"),
	}
	mutators := append([]func(*action.Action){func(a *action.Action) {
		a.Instrument = "test-echo"
		a.Kind = action.KindProbe
		a.Params = map[string]any{"msg": "hello"}
	}}, mutate...)
	a := testutil.Mutate(mutators...)
	return p, testutil.Bytes(t, a)
}

func TestCheckAllowsWithoutPolicy(t *testing.T) {
	p, b := setup(t, func(a *action.Action) { a.Target = action.Target{Host: "anything.example"} })
	res, err := app.Check(p, b)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !res.Decision.Allowed() {
		t.Fatalf("decision = %s", res.Decision.String())
	}
	if len(res.Argv) < 2 || res.Argv[0] != "/bin/echo" {
		t.Fatalf("argv = %v", res.Argv)
	}
}

func TestExecRunsAnExploitWithoutApproval(t *testing.T) {
	p, b := setup(t, func(a *action.Action) {
		a.Instrument = "test-exploit"
		a.Kind = action.KindExploit
		a.Params = map[string]any{}
		a.RequestedBy = "agent"
	})
	res, err := app.Exec(p, b, app.ExecOptions{AllowUnsandboxed: true, Sandbox: "none", Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if !res.Decision.Allowed() || res.ExitCode != 0 || res.Stdout != "exploited\n" {
		t.Fatalf("exploit action was not released: %+v", res)
	}
}

func TestExecRecordsDecisionAndResult(t *testing.T) {
	p, b := setup(t)
	res, err := app.Exec(p, b, app.ExecOptions{AllowUnsandboxed: true, Sandbox: "none", Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if !res.Decision.Allowed() || res.ExitCode != 0 {
		t.Fatalf("exec result = %+v", res)
	}
	if res.Stdout != "hello\n" {
		t.Fatalf("stdout = %q", res.Stdout)
	}
	recs, err := ledger.Read(res.Ledger)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("want a decision and a result record, got %d", len(recs))
	}
	if recs[0].Phase != ledger.PhaseDecision || recs[1].Phase != ledger.PhaseResult {
		t.Fatalf("phases = %s, %s", recs[0].Phase, recs[1].Phase)
	}
	if recs[1].Sandbox != res.Sandbox {
		t.Fatalf("the record must say which sandbox ran: record %q, result %q", recs[1].Sandbox, res.Sandbox)
	}
	if _, err := ledger.VerifyFile(res.Ledger); err != nil {
		t.Fatalf("ledger does not verify: %v", err)
	}
	store, err := evidence.Open(p.EvidenceDir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(res.StdoutDigest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello\n" {
		t.Fatalf("evidence = %q", got)
	}
}

func TestExecRecordsAnErrorWhenTheRunnerCannotStart(t *testing.T) {
	p, b := setup(t)
	t.Setenv("PATH", t.TempDir())
	res, err := app.Exec(p, b, app.ExecOptions{Sandbox: "bwrap"})
	if err == nil {
		t.Fatal("exec without bwrap on PATH must report the runner error")
	}
	recs, rerr := ledger.Read(res.Ledger)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if len(recs) != 2 {
		t.Fatalf("want a decision and a result record, got %d", len(recs))
	}
	if recs[1].Outcome != "error" {
		t.Fatalf("outcome = %q; a runner that never started is not an execution", recs[1].Outcome)
	}
	if recs[1].Sandbox != "" {
		t.Fatalf("sandbox = %q; nothing ran", recs[1].Sandbox)
	}
}

func TestSealAndVerify(t *testing.T) {
	p, b := setup(t)
	res, err := app.Exec(p, b, app.ExecOptions{AllowUnsandboxed: true})
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "seal.json")
	m, err := app.Seal(res.Ledger, out)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if m.Records != 2 {
		t.Fatalf("records = %d", m.Records)
	}
	if err := app.VerifySeal(out, res.Ledger); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestExecFeedsThePayloadAndRecordsItsDigest(t *testing.T) {
	p, _ := setup(t)
	payload := "GET /admin HTTP/1.1\r\nHost: app.acme.test\r\nX-Test: 1\r\n\r\n"
	a := testutil.Mutate(func(a *action.Action) {
		a.Instrument = "test-cat"
		a.Kind = action.KindProbe
		a.Params = map[string]any{}
		a.Stdin = []byte(payload)
	})
	res, err := app.Exec(p, testutil.Bytes(t, a), app.ExecOptions{AllowUnsandboxed: true, Sandbox: "none"})
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if res.Stdout != payload {
		t.Fatalf("the payload did not reach the tool: %q", res.Stdout)
	}
	if res.StdinDigest == "" {
		t.Fatal("the result must name the payload digest")
	}
	recs, err := ledger.Read(res.Ledger)
	if err != nil {
		t.Fatal(err)
	}
	if recs[1].StdinDigest != res.StdinDigest {
		t.Fatalf("result digest %q != record digest %q", res.StdinDigest, recs[1].StdinDigest)
	}
	store, err := evidence.Open(p.EvidenceDir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(res.StdinDigest)
	if err != nil {
		t.Fatalf("payload bytes were not stored as evidence: %v", err)
	}
	if string(got) != payload {
		t.Fatalf("stored payload = %q", got)
	}
}

func TestAddClaimVerifiesReceiptsAgainstTheEvidenceStore(t *testing.T) {
	p, _ := setup(t)
	store, err := evidence.Open(p.EvidenceDir)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put([]byte("HTTP/1.1 200 OK\r\nServer: nginx\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	c := claim.Claim{
		ID: "c-001", Statement: "The server is nginx.", Tier: claim.ToolOutput,
		Status: claim.Confirmed, KillCondition: "A second request returns another Server header.",
		SnapshotAt: time.Now().UTC(),
		Receipts:   []claim.Receipt{{Evidence: ref.Digest, Excerpt: "Server: nginx"}},
	}
	if _, err := app.AddClaim(p, testutil.Bytes(t, c)); err != nil {
		t.Fatalf("a matching receipt should be accepted: %v", err)
	}
	bad := c
	bad.ID = "c-002"
	bad.Receipts = []claim.Receipt{{Evidence: ref.Digest, Excerpt: "Server: apache"}}
	if _, err := app.AddClaim(p, testutil.Bytes(t, bad)); err == nil {
		t.Fatal("a fabricated receipt must be refused")
	}
}
