package app_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"medjed.dev/kernel/internal/action"
	"medjed.dev/kernel/internal/app"
	"medjed.dev/kernel/internal/grant"
	"medjed.dev/kernel/internal/ledger"
)

func authGrant(t *testing.T, now time.Time, mutate func(*grant.Grant)) []byte {
	t.Helper()
	g := grant.Grant{
		Version: grant.Version, ID: "grant-auth-01", Engagement: "acme-q4", IssuedBy: "operator",
		IssuedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour),
		PlanDigest:  strings.Repeat("a", 64),
		Kinds:       []action.Kind{action.KindProbe},
		Instruments: []string{"test-echo"},
		Targets:     []grant.TargetRule{{Host: "anything.example"}},
		MaxActions:  3,
	}
	if mutate != nil {
		mutate(&g)
	}
	b, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestExecAuthorizationEnforcedAndConsumed(t *testing.T) {
	p, b := setup(t, func(a *action.Action) {
		a.Instrument = "test-echo"
		a.Kind = action.KindProbe
		a.Target = action.Target{Host: "anything.example"}
		a.Params = map[string]any{"msg": "authorized"}
	})
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	gb := authGrant(t, now, nil)
	opt := app.ExecOptions{
		AllowUnsandboxed: true, Sandbox: "none", Timeout: 10 * time.Second,
		Authorization: gb, AuthStore: filepath.Join(p.LedgerDir, "auth-consumed"),
		RunID: "run-a", TaskID: "task-a", AttemptID: "att-a", Now: now,
	}
	res, err := app.Exec(p, b, opt)
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if !res.Decision.Allowed() || res.Stdout != "authorized\n" || res.AuthorizationID != "grant-auth-01" {
		t.Fatalf("result = %+v", res)
	}
	recs, err := ledger.Read(res.Ledger)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || recs[0].AuthorizationID != "grant-auth-01" || recs[0].RunID != "run-a" || recs[0].TaskID != "task-a" {
		t.Fatalf("ledger records = %+v", recs)
	}
	if _, err := ledger.VerifyFile(res.Ledger); err != nil {
		t.Fatalf("ledger verify: %v", err)
	}
	// Replay of the same action must be denied without executing again.
	replay, err := app.Exec(p, b, opt)
	if err != nil {
		t.Fatalf("replay exec: %v", err)
	}
	if replay.Decision.Allowed() || replay.Decision.Checker != "authorization" || replay.Stdout != "" {
		t.Fatalf("replay result = %+v", replay)
	}
}

func TestExecAuthorizationDeniesOutOfScope(t *testing.T) {
	p, b := setup(t, func(a *action.Action) {
		a.Instrument = "test-echo"
		a.Kind = action.KindProbe
		a.Target = action.Target{Host: "outside.example"}
		a.Params = map[string]any{"msg": "nope"}
	})
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	gb := authGrant(t, now, nil)
	res, err := app.Exec(p, b, app.ExecOptions{
		AllowUnsandboxed: true, Sandbox: "none", Timeout: 10 * time.Second,
		Authorization: gb, AuthStore: filepath.Join(p.LedgerDir, "auth-consumed"),
		RunID: "run-a", TaskID: "task-a", AttemptID: "att-a", Now: now,
	})
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if res.Decision.Allowed() || res.Stdout != "" || res.Decision.Checker != "authorization" {
		t.Fatalf("out-of-scope result = %+v", res)
	}
	// Normal local execution without --authorization remains unchanged.
	res2, err := app.Exec(p, b, app.ExecOptions{AllowUnsandboxed: true, Sandbox: "none", Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("plain exec: %v", err)
	}
	if !res2.Decision.Allowed() || res2.Stdout != "nope\n" {
		t.Fatalf("plain exec result = %+v", res2)
	}
}
