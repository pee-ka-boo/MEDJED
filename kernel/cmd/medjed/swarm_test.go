package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"medjed.dev/kernel/internal/action"
	"medjed.dev/kernel/internal/grant"
	"medjed.dev/kernel/internal/swarm"
)

func swarmTestManifests(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "instruments")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifests := map[string]string{
		"test-read.json":  `{"name":"test-read","kinds":["probe","verify"],"reversibility":"read","params":{},"argv":["/bin/echo","ok"]}`,
		"test-write.json": `{"name":"test-write","kinds":["exploit"],"reversibility":"write","params":{},"argv":["/bin/echo","written"]}`,
	}
	for name, body := range manifests {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func writeSwarmFixture(t *testing.T, instr string, now time.Time, session string) (dir, planPath, authPath string) {
	t.Helper()
	dir = t.TempDir()
	actBytes, _ := json.Marshal(action.Action{
		ID: "act-cli-1", Engagement: "eng-cli", Instrument: "test-read", Kind: action.KindProbe,
		Target: action.Target{Host: "cli.test", Port: 443, Scheme: "https"},
		Params: map[string]any{}, RequestedBy: "operator",
	})
	plan := swarm.Plan{Version: swarm.PlanVersion, PlanID: "plan-cli", Engagement: "eng-cli", Tasks: []swarm.Task{
		{ID: "t1", Action: actBytes},
	}}
	planBytes, _ := json.Marshal(plan)
	planPath = filepath.Join(dir, "plan.json")
	if err := os.WriteFile(planPath, planBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	g := grant.Grant{
		Version: grant.Version, ID: "grant-cli", Engagement: "eng-cli", IssuedBy: "operator",
		IssuedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour),
		PlanDigest:  swarm.PlanDigest(planBytes),
		Kinds:       []action.Kind{action.KindProbe, action.KindExploit},
		Instruments: []string{"test-read", "test-write"},
		Targets:     []grant.TargetRule{{Host: "*.test"}},
		MaxActions:  5,
	}
	gb, _ := json.Marshal(g)
	authPath = filepath.Join(dir, "auth.json")
	if err := os.WriteFile(authPath, gb, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = instr
	_ = session
	return dir, planPath, authPath
}

func TestSwarmCLIPreviewStartVerify(t *testing.T) {
	instr := swarmTestManifests(t)
	now := time.Now().UTC()
	dir, planPath, authPath := writeSwarmFixture(t, instr, now, "sess-cli")
	// Make the grant valid now.
	raw, _ := os.ReadFile(authPath)
	var g grant.Grant
	_ = json.Unmarshal(raw, &g)
	g.IssuedAt = now.Add(-time.Minute)
	g.ExpiresAt = now.Add(time.Hour)
	raw, _ = json.Marshal(g)
	_ = os.WriteFile(authPath, raw, 0o600)

	state := filepath.Join(dir, "state")
	ledgerDir := filepath.Join(dir, "ledger")
	evidenceDir := filepath.Join(dir, "evidence")
	out, stderr, code := run(t, "swarm", "digest", "--plan", planPath)
	if code != 0 || !strings.Contains(out, "plan_digest") {
		t.Fatalf("digest: code=%d out=%s stderr=%s", code, out, stderr)
	}
	out, stderr, code = run(t, "swarm", "preview",
		"--state", state, "--session", "sess-cli",
		"--ledger", ledgerDir, "--evidence", evidenceDir,
		"--instruments", instr, "--plan", planPath, "--authorization", authPath,
		"--workers", "1", "--timeout", "30", "--sandbox", "none", "--unsafe-direct")
	if code != 0 {
		t.Fatalf("preview: code=%d out=%s stderr=%s", code, out, stderr)
	}
	var pv struct {
		Preview swarm.Preview `json:"preview"`
	}
	if err := json.Unmarshal([]byte(out), &pv); err != nil {
		t.Fatalf("preview json: %v\n%s", err, out)
	}
	if pv.Preview.PreviewID == "" || pv.Preview.SessionID != "sess-cli" {
		t.Fatalf("preview = %+v", pv.Preview)
	}
	out, stderr, code = run(t, "swarm", "start", "--state", state, "--session", "sess-cli", "--preview", pv.Preview.PreviewID, "--wait")
	if code != 0 {
		t.Fatalf("start: code=%d out=%s stderr=%s", code, out, stderr)
	}
	var sum swarm.RunSummary
	if err := json.Unmarshal([]byte(out), &sum); err != nil {
		t.Fatalf("start json: %v\n%s", err, out)
	}
	if sum.Status != swarm.StatusFinished || sum.Result != swarm.ResultComplete || sum.Counts.Ok != 1 {
		t.Fatalf("summary = %+v", sum)
	}
	out, stderr, code = run(t, "swarm", "status", "--state", state, "--run", sum.RunID)
	if code != 0 || !strings.Contains(out, sum.RunID) {
		t.Fatalf("status: code=%d out=%s stderr=%s", code, out, stderr)
	}
	out, stderr, code = run(t, "swarm", "verify", "--state", state, "--run", sum.RunID)
	if code != 0 || !strings.Contains(out, "verified-complete") {
		t.Fatalf("verify: code=%d out=%s stderr=%s", code, out, stderr)
	}
	invDir := pv.Preview.InventoryDir
	out, stderr, code = run(t, "swarm", "inventory", "verify", "--inventory", invDir, "--engagement", "eng-cli")
	if code != 0 || !strings.Contains(out, "\"issues\": []") {
		t.Fatalf("inventory verify: code=%d out=%s stderr=%s", code, out, stderr)
	}
}

func TestSwarmCLIDetachedSupervisor(t *testing.T) {
	instr := swarmTestManifests(t)
	now := time.Now().UTC()
	dir, planPath, authPath := writeSwarmFixture(t, instr, now, "sess-detach")
	state := filepath.Join(dir, "state")
	ledgerDir := filepath.Join(dir, "ledger")
	evidenceDir := filepath.Join(dir, "evidence")
	out, stderr, code := run(t, "swarm", "preview",
		"--state", state, "--session", "sess-detach",
		"--ledger", ledgerDir, "--evidence", evidenceDir,
		"--instruments", instr, "--plan", planPath, "--authorization", authPath,
		"--workers", "1", "--timeout", "30", "--sandbox", "none", "--unsafe-direct")
	if code != 0 {
		t.Fatalf("preview: code=%d out=%s stderr=%s", code, out, stderr)
	}
	var pv struct {
		Preview swarm.Preview `json:"preview"`
	}
	if err := json.Unmarshal([]byte(out), &pv); err != nil {
		t.Fatal(err)
	}
	out, stderr, code = run(t, "swarm", "start", "--state", state, "--session", "sess-detach", "--preview", pv.Preview.PreviewID)
	if code != 0 {
		t.Fatalf("detached start: code=%d out=%s stderr=%s", code, out, stderr)
	}
	var started struct {
		Run swarm.Run `json:"run"`
	}
	if err := json.Unmarshal([]byte(out), &started); err != nil {
		t.Fatalf("start json: %v\n%s", err, out)
	}
	var status swarm.RunSummary
	for i := 0; i < 100; i++ {
		out, _, code = run(t, "swarm", "status", "--state", state, "--run", started.Run.RunID)
		if code == 0 {
			if err := json.Unmarshal([]byte(out), &status); err != nil {
				t.Fatalf("status json: %v\n%s", err, out)
			}
			if status.Status == swarm.StatusFinished || status.Status == swarm.StatusCancelled || status.Status == swarm.StatusDenied {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if status.Status != swarm.StatusFinished || status.Result != swarm.ResultComplete {
		t.Fatalf("detached run did not finish cleanly: %+v", status)
	}
}

func TestSwarmCLISignAndCheckpoint(t *testing.T) {
	instr := swarmTestManifests(t)
	now := time.Now().UTC()
	dir, planPath, authPath := writeSwarmFixture(t, instr, now, "sess-sign-cli")
	state := filepath.Join(dir, "state")
	ledgerDir := filepath.Join(dir, "ledger")
	evidenceDir := filepath.Join(dir, "evidence")
	keys := filepath.Join(dir, "keys")
	out, stderr, code := run(t, "swarm", "keygen", "--out", keys)
	if code != 0 {
		t.Fatalf("keygen: code=%d out=%s stderr=%s", code, out, stderr)
	}
	signedPath := filepath.Join(dir, "auth-signed.json")
	out, stderr, code = run(t, "swarm", "sign", "--grant", authPath, "--key", filepath.Join(keys, "swarm.key"), "--out", signedPath)
	if code != 0 {
		t.Fatalf("sign: code=%d out=%s stderr=%s", code, out, stderr)
	}
	pubPath := filepath.Join(keys, "swarm.pub")
	out, stderr, code = run(t, "swarm", "preview",
		"--state", state, "--session", "sess-sign-cli",
		"--ledger", ledgerDir, "--evidence", evidenceDir,
		"--instruments", instr, "--plan", planPath, "--authorization", signedPath,
		"--trusted-key", pubPath,
		"--workers", "1", "--timeout", "30", "--sandbox", "none", "--unsafe-direct")
	if code != 0 {
		t.Fatalf("signed preview: code=%d out=%s stderr=%s", code, out, stderr)
	}
	var pv struct {
		Preview swarm.Preview `json:"preview"`
	}
	_ = json.Unmarshal([]byte(out), &pv)
	out, stderr, code = run(t, "swarm", "start", "--state", state, "--session", "sess-sign-cli", "--preview", pv.Preview.PreviewID, "--wait")
	if code != 0 {
		t.Fatalf("signed start: code=%d out=%s stderr=%s", code, out, stderr)
	}
	var sum swarm.RunSummary
	_ = json.Unmarshal([]byte(out), &sum)
	out, stderr, code = run(t, "swarm", "verify", "--state", state, "--run", sum.RunID, "--trusted-key", pubPath)
	if code != 0 || !strings.Contains(out, "verified-complete") || !strings.Contains(out, "\"grant_signature\": \"pass\"") {
		t.Fatalf("signed verify: code=%d out=%s stderr=%s", code, out, stderr)
	}
	cpPath := filepath.Join(dir, "external", "checkpoint.json")
	out, stderr, code = run(t, "swarm", "checkpoint", "create", "--state", state, "--run", sum.RunID, "--key", filepath.Join(keys, "swarm.key"), "--out", cpPath)
	if code != 0 {
		t.Fatalf("checkpoint create: code=%d out=%s stderr=%s", code, out, stderr)
	}
	out, stderr, code = run(t, "swarm", "checkpoint", "verify", "--state", state, "--run", sum.RunID, "--checkpoint", cpPath, "--trusted-key", pubPath)
	if code != 0 || !strings.Contains(out, "\"ok\": true") {
		t.Fatalf("checkpoint verify: code=%d out=%s stderr=%s", code, out, stderr)
	}
	// Tamper result and re-check: external checkpoint must catch it.
	resPath := filepath.Join(state, "runs", sum.RunID, "results", "t1.json")
	if err := os.WriteFile(resPath, []byte(`{"tampered":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code = run(t, "swarm", "checkpoint", "verify", "--state", state, "--run", sum.RunID, "--checkpoint", cpPath, "--trusted-key", pubPath)
	if code == 0 || !strings.Contains(out, "results_digest mismatch") {
		t.Fatalf("tampered checkpoint verify: code=%d out=%s stderr=%s", code, out, stderr)
	}
}

func TestSwarmCLIAutoGrantDefault(t *testing.T) {
	instr := swarmTestManifests(t)
	now := time.Now().UTC()
	dir, planPath, _ := writeSwarmFixture(t, instr, now, "sess-auto-cli")
	state := filepath.Join(dir, "state")
	ledgerDir := filepath.Join(dir, "ledger")
	evidenceDir := filepath.Join(dir, "evidence")
	// New default: preview without --authorization auto-grants a plan-scoped grant.
	out, stderr, code := run(t, "swarm", "preview",
		"--state", state, "--session", "sess-auto-cli",
		"--ledger", ledgerDir, "--evidence", evidenceDir,
		"--instruments", instr, "--plan", planPath,
		"--workers", "1", "--timeout", "30", "--sandbox", "none", "--unsafe-direct")
	if code != 0 {
		t.Fatalf("auto-grant preview: code=%d out=%s stderr=%s", code, out, stderr)
	}
	var pv struct {
		Preview swarm.Preview `json:"preview"`
	}
	if err := json.Unmarshal([]byte(out), &pv); err != nil {
		t.Fatal(err)
	}
	if !pv.Preview.AutoGranted || pv.Preview.GrantID == "" {
		t.Fatalf("preview did not auto-grant: %+v", pv.Preview)
	}
	out, stderr, code = run(t, "swarm", "start", "--state", state, "--session", "sess-auto-cli", "--preview", pv.Preview.PreviewID, "--wait")
	if code != 0 {
		t.Fatalf("auto-grant start: code=%d out=%s stderr=%s", code, out, stderr)
	}
	var sum swarm.RunSummary
	_ = json.Unmarshal([]byte(out), &sum)
	if sum.Result != swarm.ResultComplete || sum.Counts.Ok != 1 {
		t.Fatalf("auto-grant run summary = %+v", sum)
	}
	// Read-only flag rejects a write task under auto-grant.
	writePlan := swarm.Plan{Version: swarm.PlanVersion, PlanID: "plan-cli-write", Engagement: "eng-cli", Tasks: []swarm.Task{{
		ID: "tw", Action: mustAction(t, "act-cli-w", "test-write", action.KindExploit, "cli.test", 443),
	}}}
	wp, _ := json.Marshal(writePlan)
	wpath := filepath.Join(dir, "plan-write.json")
	_ = os.WriteFile(wpath, wp, 0o600)
	out, stderr, code = run(t, "swarm", "preview",
		"--state", filepath.Join(dir, "state-w"), "--session", "sess-auto-cli",
		"--ledger", ledgerDir, "--evidence", evidenceDir,
		"--instruments", instr, "--plan", wpath, "--read-only",
		"--workers", "1", "--timeout", "30", "--sandbox", "none", "--unsafe-direct")
	if code == 0 || !strings.Contains(stderr, "read-only") {
		t.Fatalf("read-only write preview should fail: code=%d out=%s stderr=%s", code, out, stderr)
	}
}

func mustAction(t *testing.T, id, instrument string, kind action.Kind, host string, port int) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(action.Action{
		ID: id, Engagement: "eng-cli", Instrument: instrument, Kind: kind,
		Target: action.Target{Host: host, Port: port, Scheme: "https"},
		Params: map[string]any{}, RequestedBy: "operator",
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}
