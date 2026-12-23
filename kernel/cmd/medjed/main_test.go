package main_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"medjed.dev/kernel/internal/action"
	"medjed.dev/kernel/internal/ledger"
	"medjed.dev/kernel/internal/testutil"
)

var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "medjed-bin-*")
	if err != nil {
		panic(err)
	}
	bin := filepath.Join(dir, "medjed")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Stdout = os.Stderr
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		panic(err)
	}
	binary = bin
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func run(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	return stdout.String(), stderr.String(), code
}

type fixture struct {
	dir    string
	action string
}

func setup(t *testing.T, mutate ...func(*action.Action)) fixture {
	t.Helper()
	dir := t.TempDir()
	a := testutil.Mutate(mutate...)
	actionPath := filepath.Join(dir, "action.json")
	if err := os.WriteFile(actionPath, testutil.Bytes(t, a), 0o640); err != nil {
		t.Fatal(err)
	}
	return fixture{dir: dir, action: actionPath}
}

func TestVersion(t *testing.T) {
	out, _, code := run(t, "version")
	if code != 0 || !strings.Contains(out, "medjed") {
		t.Fatalf("version: code=%d out=%q", code, out)
	}
}

func TestCheckAllowExitsZero(t *testing.T) {
	f := setup(t, func(a *action.Action) {
		a.Instrument = "nmap"
		a.Kind = action.KindProbe
		a.Params = map[string]any{"profile": "top100"}
	})
	out, _, code := run(t, "check", "--action", f.action, "--ledger", filepath.Join(f.dir, "ledger"))
	if code != 0 {
		t.Fatalf("code = %d, out = %s", code, out)
	}
	if !strings.Contains(out, `"verdict": "allow"`) {
		t.Fatalf("out = %s", out)
	}
}

func TestExploitCheckExitsZeroWithoutApproval(t *testing.T) {
	instDir := filepath.Join(t.TempDir(), "instruments")
	if err := os.MkdirAll(instDir, 0o750); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"msf","kinds":["exploit"],"reversibility":"write","params":{},"argv":["/bin/echo","x"]}`
	if err := os.WriteFile(filepath.Join(instDir, "msf.json"), []byte(manifest), 0o640); err != nil {
		t.Fatal(err)
	}
	f := setup(t, func(a *action.Action) {
		a.Instrument = "msf"
		a.Kind = action.KindExploit
		a.Params = map[string]any{}
	})
	out, _, code := run(t, "check", "--action", f.action,
		"--ledger", filepath.Join(f.dir, "ledger"), "--instruments", instDir)
	if code != 0 || !strings.Contains(out, `"verdict": "allow"`) {
		t.Fatalf("exploit check must allow without approval: code=%d out=%s", code, out)
	}
}

func TestExecSealAndVerifyInASecondProcess(t *testing.T) {
	instDir := filepath.Join(t.TempDir(), "instruments")
	if err := os.MkdirAll(instDir, 0o750); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"test-echo","kinds":["probe"],"reversibility":"read","params":{},"argv":["/bin/echo","hello"]}`
	if err := os.WriteFile(filepath.Join(instDir, "echo.json"), []byte(manifest), 0o640); err != nil {
		t.Fatal(err)
	}
	f := setup(t, func(a *action.Action) {
		a.Instrument = "test-echo"
		a.Kind = action.KindProbe
		a.Params = map[string]any{}
	})
	ledgerDir := filepath.Join(f.dir, "ledger")
	evidenceDir := filepath.Join(f.dir, "evidence")
	out, stderr, code := run(t, "exec", "--action", f.action,
		"--ledger", ledgerDir, "--evidence", evidenceDir, "--instruments", instDir,
		"--unsafe-direct", "--timeout", "10")
	if code != 0 {
		t.Fatalf("exec: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(out, `"stdout": "hello\n"`) {
		t.Fatalf("out = %s", out)
	}
	ledgers, err := filepath.Glob(filepath.Join(ledgerDir, "*.jsonl"))
	if err != nil || len(ledgers) != 1 {
		t.Fatalf("ledger files = %v (%v)", ledgers, err)
	}
	sealPath := filepath.Join(f.dir, "seal.json")
	if _, stderr, code := run(t, "seal", "--ledger", ledgers[0], "--out", sealPath); code != 0 {
		t.Fatalf("seal: code=%d stderr=%s", code, stderr)
	}
	if out, stderr, code := run(t, "seal", "verify", "--seal", sealPath, "--ledger", ledgers[0]); code != 0 {
		t.Fatalf("verify in a fresh process: code=%d out=%s stderr=%s", code, out, stderr)
	}
	// Appending to a sealed ledger must fail verification.
	fh, err := os.OpenFile(ledgers[0], os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	fh.Close()
	if _, _, code := run(t, "seal", "verify", "--seal", sealPath, "--ledger", ledgers[0]); code == 0 {
		t.Fatal("a ledger appended to after sealing must not verify")
	}
}

func TestExecReadsMedjedExtraEnv(t *testing.T) {
	instDir := filepath.Join(t.TempDir(), "instruments")
	if err := os.MkdirAll(instDir, 0o750); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"test-env","kinds":["probe"],"reversibility":"read","params":{},"argv":["/usr/bin/env"]}`
	if err := os.WriteFile(filepath.Join(instDir, "env.json"), []byte(manifest), 0o640); err != nil {
		t.Fatal(err)
	}
	f := setup(t, func(a *action.Action) {
		a.Instrument = "test-env"
		a.Kind = action.KindProbe
		a.Params = map[string]any{}
	})
	cmd := exec.Command(binary, "exec", "--action", f.action,
		"--ledger", filepath.Join(f.dir, "ledger"),
		"--evidence", filepath.Join(f.dir, "evidence"),
		"--instruments", instDir,
		"--unsafe-direct", "--timeout", "10",
		"--env", "HTTP_PROXY=http://127.0.0.1:9")
	cmd.Env = append(os.Environ(),
		"MEDJED_EXTRA_ENV=HTTP_PROXY=http://127.0.0.1:20120\nHTTPS_PROXY=http://127.0.0.1:20120")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("exec: %v: %s", err, out)
	}
	if !strings.Contains(string(out), "HTTPS_PROXY=http://127.0.0.1:20120") {
		t.Fatalf("MEDJED_EXTRA_ENV entry missing from child environment:\n%s", out)
	}
	if !strings.Contains(string(out), "HTTP_PROXY=http://127.0.0.1:9") {
		t.Fatalf("explicit --env entry missing from child environment:\n%s", out)
	}
	if strings.Contains(string(out), "HTTP_PROXY=http://127.0.0.1:20120") {
		t.Fatalf("MEDJED_EXTRA_ENV overrode an explicit --env entry:\n%s", out)
	}
}

func TestIntelQuery(t *testing.T) {
	dir := t.TempDir()
	row := `{"cve":"CVE-2024-4577","title":"PHP CGI RCE","product":"PHP","primary":true,"source":"CVE/a.md"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "cve-index.jsonl"), []byte(row), 0o640); err != nil {
		t.Fatal(err)
	}
	out, _, code := run(t, "intel", "--corpus", dir, "--cve", "CVE-2024-4577")
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(out, "PHP CGI RCE") {
		t.Fatalf("out = %s", out)
	}
}

func TestUnknownCommandIsUsage(t *testing.T) {
	_, _, code := run(t, "frobnicate")
	if code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
}

func TestActionDecodeErrorIsNotADenial(t *testing.T) {
	f := setup(t)
	if err := os.WriteFile(f.action, []byte(`{"id":"x"}`), 0o640); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := run(t, "check", "--action", f.action)
	if code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "action") {
		t.Fatalf("stderr = %s", stderr)
	}
}

func TestJSONOutputIsValid(t *testing.T) {
	f := setup(t, func(a *action.Action) {
		a.Instrument = "nmap"
		a.Kind = action.KindProbe
		a.Params = map[string]any{"profile": "top100"}
	})
	out, _, _ := run(t, "check", "--action", f.action, "--ledger", filepath.Join(f.dir, "ledger"))
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("check did not print JSON: %v\n%s", err, out)
	}
	if v["decision"] == nil {
		t.Fatalf("no decision in %v", v)
	}
}

func TestClaimAddVerifiesTheReceiptAndReports(t *testing.T) {
	instDir := filepath.Join(t.TempDir(), "instruments")
	if err := os.MkdirAll(instDir, 0o750); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"test-echo","kinds":["probe"],"reversibility":"read","params":{},"argv":["/bin/echo","ok"]}`
	if err := os.WriteFile(filepath.Join(instDir, "echo.json"), []byte(manifest), 0o640); err != nil {
		t.Fatal(err)
	}
	payload := "HTTP/1.1 200 OK\r\nServer: nginx\r\n\r\n"
	f := setup(t, func(a *action.Action) {
		a.Instrument = "test-echo"
		a.Kind = action.KindProbe
		a.Params = map[string]any{}
		a.Stdin = []byte(payload)
	})
	ledgerDir := filepath.Join(f.dir, "ledger")
	evidenceDir := filepath.Join(f.dir, "evidence")
	out, stderr, code := run(t, "exec", "--action", f.action,
		"--ledger", ledgerDir, "--evidence", evidenceDir, "--instruments", instDir,
		"--unsafe-direct", "--timeout", "10")
	if code != 0 {
		t.Fatalf("exec: code=%d stderr=%s", code, stderr)
	}
	var execResult map[string]any
	if err := json.Unmarshal([]byte(out), &execResult); err != nil {
		t.Fatal(err)
	}
	digest, _ := execResult["stdin_digest"].(string)
	if digest == "" {
		t.Fatal("exec did not record a payload digest")
	}
	claimsPath := filepath.Join(f.dir, "claims.jsonl")
	claimDoc := map[string]any{
		"id": "c-001", "statement": "The edge responds as nginx.",
		"source_tier": "tool_output", "status": "confirmed",
		"kill_condition": "A second request omits the Server header.",
		"snapshot_at":    "2026-12-08T12:00:00Z",
		"receipts":       []map[string]string{{"evidence": digest, "excerpt": "Server: nginx"}},
	}
	claimPath := filepath.Join(f.dir, "claim.json")
	if err := os.WriteFile(claimPath, testutil.Bytes(t, claimDoc), 0o640); err != nil {
		t.Fatal(err)
	}
	if out, stderr, code := run(t, "claim", "add", "--claims", claimsPath, "--evidence", evidenceDir, "--claim", claimPath); code != 0 {
		t.Fatalf("claim add: code=%d out=%s stderr=%s", code, out, stderr)
	}
	report, _, code := run(t, "claim", "report", "--claims", claimsPath, "--markdown")
	if code != 0 || !strings.Contains(report, "c-001") {
		t.Fatalf("report: code=%d out=%s", code, report)
	}
	bad := map[string]any{}
	for k, v := range claimDoc {
		bad[k] = v
	}
	bad["id"] = "c-002"
	bad["receipts"] = []map[string]string{{"evidence": digest, "excerpt": "Server: apache"}}
	if err := os.WriteFile(claimPath, testutil.Bytes(t, bad), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, _, code := run(t, "claim", "add", "--claims", claimsPath, "--evidence", evidenceDir, "--claim", claimPath); code == 0 {
		t.Fatal("a fabricated receipt must not be recorded")
	}
}

func TestInstrumentsListsTheManifestDirectory(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"name":"test-echo","kinds":["probe"],"reversibility":"read","params":{},"argv":["/bin/echo","ok"]}`
	if err := os.WriteFile(filepath.Join(dir, "echo.json"), []byte(manifest), 0o640); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := run(t, "instruments", "--instruments", dir)
	if code != 0 {
		t.Fatalf("instruments: code=%d stderr=%s", code, stderr)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(out), &entries); err != nil {
		t.Fatalf("instruments did not print JSON: %v\n%s", err, out)
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e["name"].(string)] = true
	}
	if !names["test-echo"] {
		t.Fatalf("the manifest was not listed: %v", names)
	}
	if !names["nmap"] {
		t.Fatalf("the built-in registry must still be listed: %v", names)
	}
	if len(entries) != 4 {
		t.Fatalf("want 3 built-ins + 1 manifest, got %d", len(entries))
	}
}

// fakeEgress answers one control request with one reply. It is a protocol
// double over a real unix socket, so the command path is exercised end to end.
func fakeEgress(t *testing.T, reply string) string {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "control.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = bufio.NewReader(conn).ReadString('\n')
		_, _ = conn.Write([]byte(reply + "\n"))
	}()
	return socket
}

func TestEgressStatusRoundTrip(t *testing.T) {
	socket := fakeEgress(t, `{"ok":true,"status":{"class":"web","node":"n1"}}`)
	out, stderr, code := run(t, "egress", "status", "--class", "web", "--socket", socket)
	if code != 0 {
		t.Fatalf("egress status: code=%d stderr=%s", code, stderr)
	}
	var status map[string]any
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatalf("egress status did not print JSON: %v\n%s", err, out)
	}
	if status["class"] != "web" || status["node"] != "n1" {
		t.Fatalf("status payload = %v", status)
	}
}

func TestEgressRefusalIsAnError(t *testing.T) {
	socket := fakeEgress(t, `{"ok":false,"error":"not elected"}`)
	_, stderr, code := run(t, "egress", "status", "--class", "web", "--socket", socket)
	if code == 0 {
		t.Fatal("a refused control request exited 0")
	}
	if !strings.Contains(stderr, "not elected") {
		t.Fatalf("stderr does not explain the refusal: %s", stderr)
	}
}

func TestEgressRequiresClass(t *testing.T) {
	_, _, code := run(t, "egress", "status")
	if code != 2 {
		t.Fatalf("missing --class exited %d, want 2", code)
	}
}

func TestLedgerVerifyRefusesAHeadlessTruncation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engagement.jsonl")
	l, err := ledger.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := l.Append(ledger.Record{
			Engagement: "acme-q4", Phase: ledger.PhaseDecision, Verdict: "allow", Build: "test",
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, stderr, code := run(t, "ledger", "verify", "--ledger", path); code != 0 {
		t.Fatalf("clean ledger verify: code=%d stderr=%s", code, stderr)
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if err := os.WriteFile(path, []byte(strings.Join(lines[:2], "\n")+"\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path + ".head"); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := run(t, "ledger", "verify", "--ledger", path)
	if code == 0 {
		t.Fatal("a headless truncated ledger verified")
	}
	if !strings.Contains(stderr, "head") {
		t.Fatalf("stderr does not name the missing head: %s", stderr)
	}
	if _, stderr, code := run(t, "ledger", "verify", "--ledger", path, "--allow-missing-head"); code != 0 {
		t.Fatalf("the explicit legacy flag did not verify the chain: code=%d stderr=%s", code, stderr)
	}
}

func TestSealRefusesAnEmptyProxyIndex(t *testing.T) {
	f := setup(t)
	path := filepath.Join(f.dir, "ledger", "acme-q4.jsonl")
	l, err := ledger.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append(ledger.Record{
		Engagement: "acme-q4", Phase: ledger.PhaseDecision, Verdict: "allow", Build: "test",
	}); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(f.dir, "empty.jsonl")
	if err := os.WriteFile(empty, nil, 0o640); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := run(t, "seal", "--ledger", path, "--out", filepath.Join(f.dir, "seal.json"), "--proxy-index", empty)
	if code == 0 {
		t.Fatal("seal accepted an empty proxy index")
	}
	if !strings.Contains(stderr, "empty") {
		t.Fatalf("stderr does not name the empty index: %s", stderr)
	}
}
