package swarm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"medjed.dev/kernel/internal/action"
	"medjed.dev/kernel/internal/app"
	"medjed.dev/kernel/internal/grant"
	"medjed.dev/kernel/internal/ledger"
)

type fixture struct {
	dir       string
	state     string
	ledger    string
	evidence  string
	instr     string
	inventory string
	now       time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	instr := filepath.Join(dir, "instruments")
	if err := os.MkdirAll(instr, 0o700); err != nil {
		t.Fatal(err)
	}
	manifests := map[string]string{
		"test-read.json":  `{"name":"test-read","kinds":["probe","verify"],"reversibility":"read","params":{},"argv":["/bin/echo","ok"]}`,
		"test-write.json": `{"name":"test-write","kinds":["exploit"],"reversibility":"write","params":{},"argv":["/bin/echo","written"]}`,
		"test-fail.json":  `{"name":"test-fail","kinds":["probe"],"reversibility":"read","params":{},"argv":["/bin/false"]}`,
	}
	for name, body := range manifests {
		if err := os.WriteFile(filepath.Join(instr, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &fixture{
		dir: dir, state: filepath.Join(dir, "state"),
		ledger: filepath.Join(dir, "ledger"), evidence: filepath.Join(dir, "evidence"),
		instr: instr, inventory: filepath.Join(dir, "inventory"),
		now: time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC),
	}
}

func (f *fixture) previewOpts(session string) PreviewOptions {
	return PreviewOptions{
		StateDir: f.state, SessionID: session,
		LedgerDir: f.ledger, EvidenceDir: f.evidence,
		InstrumentsDir: f.instr, InventoryDir: f.inventory,
		Workers: 2, TimeoutSeconds: 30,
		AllowUnsandboxed: true, Sandbox: "none",
	}
}

func (f *fixture) staticTask(t *testing.T, id string, a action.Action, deps ...string) Task {
	t.Helper()
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	return Task{ID: id, Action: b, DependsOn: deps}
}

func (f *fixture) planBytes(t *testing.T, tasks ...Task) []byte {
	t.Helper()
	p := Plan{Version: PlanVersion, PlanID: "plan-1", Engagement: "eng-1", Tasks: tasks}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func testAction(id, instrument string, kind action.Kind, host string, port int) action.Action {
	return action.Action{
		ID: "act-" + id, Engagement: "eng-1", Instrument: instrument, Kind: kind,
		Target: action.Target{Host: host, Port: port, Scheme: "https"},
		Params: map[string]any{}, RequestedBy: "operator",
	}
}

func (f *fixture) grantBytes(t *testing.T, plan []byte, mutate func(*grant.Grant)) []byte {
	t.Helper()
	g := grant.Grant{
		Version: grant.Version, ID: "grant-01", Engagement: "eng-1", IssuedBy: "operator",
		IssuedAt: f.now.Add(-time.Minute), ExpiresAt: f.now.Add(time.Hour),
		PlanDigest:  PlanDigest(plan),
		Kinds:       []action.Kind{action.KindProbe, action.KindVerify, action.KindExploit},
		Instruments: []string{"test-read", "test-write", "test-fail"},
		Targets:     []grant.TargetRule{{Host: "*.test"}},
		MaxActions:  20, MaxConcurrent: 4,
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

func (f *fixture) previewStartRun(t *testing.T, plan, auth []byte, session string) (PreviewResult, RunSummary) {
	t.Helper()
	t.Setenv("MEDJED_SWARM_SESSION", session)
	pv, err := CreatePreview(plan, auth, f.previewOpts(session), f.now)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	run, err := StartPreview(f.state, pv.Preview.PreviewID, f.now)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	sum, err := RunLocal(context.Background(), RunOptions{
		StateDir: f.state, RunID: run.RunID,
		Now: func() time.Time { return f.now },
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return pv, sum
}

func TestCompleteRunSharedInventory(t *testing.T) {
	f := newFixture(t)
	plan := f.planBytes(t,
		f.staticTask(t, "t1", testAction("a1", "test-read", action.KindProbe, "a.test", 443)),
		f.staticTask(t, "t2", testAction("a2", "test-read", action.KindProbe, "b.test", 443)),
		f.staticTask(t, "t3", testAction("a3", "test-write", action.KindExploit, "a.test", 443)),
	)
	auth := f.grantBytes(t, plan, nil)
	pv, sum := f.previewStartRun(t, plan, auth, "sess-one")
	if pv.Preview.SessionID != "sess-one" || pv.Preview.InventoryDir != f.inventory {
		t.Fatalf("preview binding = %+v", pv.Preview)
	}
	if pv.Inventory.Exists {
		t.Fatal("inventory should not exist before run")
	}
	if pv.Preview.ReadOnlyTasks != 2 || pv.Preview.WriteTasks != 1 || pv.Preview.Tasks != 3 {
		t.Fatalf("preview counts = %+v", pv.Preview)
	}
	if sum.Status != StatusFinished || sum.Result != ResultComplete {
		t.Fatalf("summary = %+v", sum)
	}
	if sum.Counts.Total != 3 || sum.Counts.Ok != 3 {
		t.Fatalf("counts = %+v", sum.Counts)
	}
	v, err := Verify(f.state, sum.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Verdict != VerdictVerifiedComplete {
		t.Fatalf("verify = %+v", v)
	}
	if v.Assurance["inventory"] != "pass" {
		t.Fatalf("inventory assurance = %v", v.Assurance)
	}
	if _, err := ledger.VerifyFile(filepath.Join(f.ledger, "eng-1.jsonl")); err != nil {
		t.Fatalf("ledger verify: %v", err)
	}
	inv, err := OpenInventory(f.inventory, "eng-1", false, f.now)
	if err != nil {
		t.Fatal(err)
	}
	for _, taskID := range []string{"t1", "t2", "t3"} {
		if !inv.HasNode("observation:" + sum.RunID + ":" + taskID) {
			t.Fatalf("missing observation node for %s", taskID)
		}
	}
	if !inv.HasNode("host:a.test") || !inv.HasNode("port:a.test:443/https") {
		t.Fatal("missing seeded target nodes")
	}
	if _, issues, err := VerifyInventory(f.inventory, "eng-1"); err != nil || len(issues) != 0 {
		t.Fatalf("inventory verify: %v issues=%v", err, issues)
	}
	// Evidence bytes referenced by a task result must exist.
	for _, task := range sum.Tasks {
		if task.StdoutDigest == "" {
			t.Fatalf("task %s has no stdout digest", task.TaskID)
		}
		p := filepath.Join(f.evidence, task.StdoutDigest[:2], task.StdoutDigest)
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("evidence missing: %v", err)
		}
	}
}

func TestForEachFanoutRequiresAndEmit(t *testing.T) {
	f := newFixture(t)
	inv, err := OpenInventory(f.inventory, "eng-1", true, f.now)
	if err != nil {
		t.Fatal(err)
	}
	for i, host := range []string{"a.test", "b.test"} {
		if err := inv.UpsertNode(GraphNode{
			ID: "port:" + host + ":443/https", Type: "port", Label: host,
			Attributes: map[string]any{"host": host, "ip": []string{"10.0.0.1", "10.0.0.2"}[i], "port": 443, "scheme": "https"},
			Provenance: Provenance{Source: "seed", At: f.now},
		}, f.now); err != nil {
			t.Fatal(err)
		}
	}
	if err := inv.WriteGraphSnapshot(f.now); err != nil {
		t.Fatal(err)
	}
	fanout := Task{
		ID: "fanout", Discipline: DisciplinePivot,
		ForEach: &ForEach{
			Select: GraphSelector{NodeType: "port", Where: map[string]string{"port": "443"}},
			Max:    4,
			Action: ActionTemplate{Instrument: "test-read", Kind: action.KindProbe, Params: map[string]any{}, RequestedBy: "operator"},
		},
		Emit: &EmitSpec{
			Nodes: []EmitNode{{
				ID: "artifact:{{node_id}}", Type: "artifact",
				Attributes: map[string]string{"host": "{{target.host}}", "activity": "pivot"},
			}},
			Edges: []EmitEdge{{
				From: "{{observation_id}}", Rel: "emitted", To: "artifact:{{node_id}}",
			}},
		},
	}
	follow := f.staticTask(t, "follow", testAction("a-follow", "test-read", action.KindProbe, "a.test", 443))
	follow.Requires = []GraphSelector{{NodeType: "artifact", Where: map[string]string{"activity": "pivot"}}}
	plan := f.planBytes(t, fanout, follow)
	auth := f.grantBytes(t, plan, nil)
	pv, sum := f.previewStartRun(t, plan, auth, "sess-graph")
	if !pv.Inventory.Exists || pv.Inventory.Nodes != 2 || pv.Tasks[0].MaxInstances != 4 {
		t.Fatalf("preview = %+v", pv)
	}
	if sum.Result != ResultComplete {
		t.Fatalf("summary = %+v", sum)
	}
	if sum.Counts.Expanded != 1 || sum.Counts.Ok != 3 {
		t.Fatalf("counts = %+v", sum.Counts)
	}
	v, err := Verify(f.state, sum.RunID)
	if err != nil || v.Verdict != VerdictVerifiedComplete {
		t.Fatalf("verify = %+v err=%v", v, err)
	}
	inv, _ = OpenInventory(f.inventory, "eng-1", false, f.now)
	nodes, _ := inv.Select(GraphSelector{NodeType: "artifact"})
	if len(nodes) != 2 {
		t.Fatalf("artifact nodes = %d, want 2", len(nodes))
	}
}

func TestAgentSocialDisciplineAndEmit(t *testing.T) {
	f := newFixture(t)
	good := f.staticTask(t, "assistant", testAction("a-assist", "test-read", action.KindProbe, "agent.test", 443))
	good.Discipline = DisciplineAgentSocial
	good.Emit = &EmitSpec{Nodes: []EmitNode{{
		ID: "agent_surface:{{target.host}}", Type: "agent_surface",
		Attributes: map[string]string{"host": "{{target.host}}", "activity": "agent-social"},
	}}}
	plan := f.planBytes(t, good)
	auth := f.grantBytes(t, plan, nil)
	_, sum := f.previewStartRun(t, plan, auth, "sess-se")
	if sum.Result != ResultComplete || sum.Counts.Ok != 1 {
		t.Fatalf("summary = %+v", sum)
	}
	v, _ := Verify(f.state, sum.RunID)
	if v.Verdict != VerdictVerifiedComplete {
		t.Fatalf("verify = %+v", v)
	}
	inv, _ := OpenInventory(f.inventory, "eng-1", false, f.now)
	if !inv.HasNode("agent_surface:agent.test") {
		t.Fatal("agent_surface emit node missing")
	}
	obs, _ := inv.Select(GraphSelector{NodeType: "observation", Where: map[string]string{"activity": "agent-social"}})
	if len(obs) != 1 {
		t.Fatalf("agent-social observation count = %d", len(obs))
	}
	// agent-social discipline must refuse write actions.
	bad := f.staticTask(t, "assistant-bad", testAction("a-bad", "test-write", action.KindExploit, "agent.test", 443))
	bad.Discipline = DisciplineAgentSocial
	if _, err := CreatePreview(f.planBytes(t, bad), f.grantBytes(t, f.planBytes(t, bad), nil), f.previewOpts("sess-se"), f.now); err == nil {
		t.Fatal("agent-social write action must be refused")
	}
}

func TestDependencyBlockedAndFailures(t *testing.T) {
	f := newFixture(t)
	plan := f.planBytes(t,
		f.staticTask(t, "boom", testAction("a1", "test-fail", action.KindProbe, "a.test", 443)),
		f.staticTask(t, "blocked", testAction("a2", "test-read", action.KindProbe, "b.test", 443), "boom"),
	)
	auth := f.grantBytes(t, plan, nil)
	_, sum := f.previewStartRun(t, plan, auth, "sess-fail")
	if sum.Counts.Failed != 1 || sum.Counts.Blocked != 1 || sum.Result != ResultFailed {
		t.Fatalf("summary = %+v", sum)
	}
	v, err := Verify(f.state, sum.RunID)
	if err != nil || v.Verdict != VerdictVerifiedWithFailure {
		t.Fatalf("verify = %+v err=%v", v, err)
	}
}

func TestVerifyTamperOrphanIncomplete(t *testing.T) {
	runSimple := func(t *testing.T) (*fixture, RunSummary) {
		f := newFixture(t)
		plan := f.planBytes(t, f.staticTask(t, "t1", testAction("a1", "test-read", action.KindProbe, "a.test", 443)))
		auth := f.grantBytes(t, plan, nil)
		_, sum := f.previewStartRun(t, plan, auth, "sess-verify")
		return f, sum
	}
	t.Run("events", func(t *testing.T) {
		f, sum := runSimple(t)
		p := filepath.Join(f.state, "runs", sum.RunID, "events.jsonl")
		fh, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fh.WriteString("{\"bad\":true}\n")
		fh.Close()
		v, _ := Verify(f.state, sum.RunID)
		if v.Verdict != VerdictInvalid {
			t.Fatalf("tampered events verdict = %+v", v)
		}
	})
	t.Run("evidence", func(t *testing.T) {
		f, sum := runSimple(t)
		digest := sum.Tasks[0].StdoutDigest
		p := filepath.Join(f.evidence, digest[:2], digest)
		if err := os.WriteFile(p, []byte("tampered"), 0o600); err != nil {
			t.Fatal(err)
		}
		v, _ := Verify(f.state, sum.RunID)
		if v.Verdict != VerdictInvalid {
			t.Fatalf("tampered evidence verdict = %+v", v)
		}
	})
	t.Run("orphan", func(t *testing.T) {
		f, sum := runSimple(t)
		resPath := filepath.Join(f.state, "runs", sum.RunID, "results", "t1.json")
		if err := os.Remove(resPath); err != nil {
			t.Fatal(err)
		}
		v, _ := Verify(f.state, sum.RunID)
		if v.Verdict != VerdictIndeterminate {
			t.Fatalf("orphan verdict = %+v", v)
		}
	})
	t.Run("incomplete", func(t *testing.T) {
		f, sum := runSimple(t)
		_ = os.Remove(filepath.Join(f.state, "runs", sum.RunID, "results", "t1.json"))
		_ = os.RemoveAll(filepath.Join(f.state, "runs", sum.RunID, "attempts", "t1"))
		v, _ := Verify(f.state, sum.RunID)
		if v.Verdict != VerdictIncomplete {
			t.Fatalf("incomplete verdict = %+v", v)
		}
	})
}

func TestPreviewRejectionsAndSessionIsolation(t *testing.T) {
	f := newFixture(t)
	plan := f.planBytes(t, f.staticTask(t, "t1", testAction("a1", "test-read", action.KindProbe, "a.test", 443)))
	auth := f.grantBytes(t, plan, nil)

	// Wrong plan digest.
	badDigest := f.grantBytes(t, plan, func(g *grant.Grant) { g.PlanDigest = strings.Repeat("0", 64) })
	if _, err := CreatePreview(plan, badDigest, f.previewOpts("sess-x"), f.now); err == nil {
		t.Fatal("wrong plan digest must fail preview")
	}
	// Out of scope target.
	badPlan := f.planBytes(t, f.staticTask(t, "t1", testAction("a1", "test-read", action.KindProbe, "a.example.org", 443)))
	if _, err := CreatePreview(badPlan, f.grantBytes(t, badPlan, nil), f.previewOpts("sess-x"), f.now); err == nil {
		t.Fatal("out-of-scope target must fail preview")
	}
	// Workers exceed max_concurrent.
	if _, err := CreatePreview(plan, f.grantBytes(t, plan, func(g *grant.Grant) { g.MaxConcurrent = 1 }), f.previewOpts("sess-x"), f.now); err == nil {
		t.Fatal("workers > max_concurrent must fail preview")
	}
	// Forward dependency and duplicate task ids.
	fwd := f.planBytes(t,
		Task{ID: "first", Action: json.RawMessage(`{}`), DependsOn: []string{"second"}},
		f.staticTask(t, "second", testAction("a2", "test-read", action.KindProbe, "a.test", 443)),
	)
	if _, err := ValidatePlan(fwd, appPaths(f)); err == nil {
		t.Fatal("forward dependency must be rejected")
	}
	// Preview expiry.
	pv, err := CreatePreview(plan, auth, f.previewOpts("sess-x"), f.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEDJED_SWARM_SESSION", "sess-x")
	if _, err := StartPreview(f.state, pv.Preview.PreviewID, f.now.Add(PreviewTTL+time.Minute)); err == nil {
		t.Fatal("expired preview must be rejected")
	}
	// Session binding mismatch.
	t.Setenv("MEDJED_SWARM_SESSION", "other-session")
	if _, err := StartPreview(f.state, pv.Preview.PreviewID, f.now); err == nil {
		t.Fatal("session mismatch must reject start")
	}
	t.Setenv("MEDJED_SWARM_SESSION", "sess-x")
	run1, err := StartPreview(f.state, pv.Preview.PreviewID, f.now)
	if err != nil {
		t.Fatal(err)
	}
	// One active run per state root.
	pv2, err := CreatePreview(plan, auth, f.previewOpts("sess-x"), f.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StartPreview(f.state, pv2.Preview.PreviewID, f.now); err == nil {
		t.Fatal("second active run in same state root must be refused")
	}
	// Cancelling the queued run allows another start.
	if _, err := Cancel(f.state, run1.RunID, f.now); err != nil {
		t.Fatal(err)
	}
	if _, err := StartPreview(f.state, pv2.Preview.PreviewID, f.now); err != nil {
		t.Fatalf("start after cancel: %v", err)
	}
	t.Setenv("MEDJED_SWARM_SESSION", "")

	// Two separate session state roots can be active at once and do not mix.
	fA, fB := newFixture(t), newFixture(t)
	planA := fA.planBytes(t, fA.staticTask(t, "ta", testAction("aa", "test-read", action.KindProbe, "a.test", 443)))
	planB := fB.planBytes(t, fB.staticTask(t, "tb", testAction("ab", "test-read", action.KindProbe, "b.test", 443)))
	pvA, _ := CreatePreview(planA, fA.grantBytes(t, planA, nil), fA.previewOpts("sess-a"), fA.now)
	pvB, _ := CreatePreview(planB, fB.grantBytes(t, planB, nil), fB.previewOpts("sess-b"), fB.now)
	t.Setenv("MEDJED_SWARM_SESSION", "sess-a")
	runA, err := StartPreview(fA.state, pvA.Preview.PreviewID, fA.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEDJED_SWARM_SESSION", "sess-b")
	if _, err := StartPreview(fB.state, pvB.Preview.PreviewID, fB.now); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEDJED_SWARM_SESSION", "sess-a")
	if _, err := RunLocal(context.Background(), RunOptions{StateDir: fA.state, RunID: runA.RunID, Now: func() time.Time { return fA.now }}); err != nil {
		t.Fatal(err)
	}
	sumA, _ := BuildSummary(fA.state, runA.RunID)
	if sumA.SessionID != "sess-a" || len(sumA.Tasks) != 1 || sumA.Tasks[0].TaskID != "ta" {
		t.Fatalf("session A summary = %+v", sumA)
	}
}

func TestPreviewDefaultWorkersScaleAndClamp(t *testing.T) {
	f := newFixture(t)
	tasks := make([]Task, 0, MaxWorkers+4)
	for i := 0; i < MaxWorkers+4; i++ {
		tasks = append(tasks, f.staticTask(t, fmt.Sprintf("t%03d", i),
			testAction(fmt.Sprintf("a%03d", i), "test-read", action.KindProbe, "a.test", 4000+i)))
	}
	plan := f.planBytes(t, tasks...)
	auth := f.grantBytes(t, plan, func(g *grant.Grant) { g.MaxActions = len(tasks); g.MaxConcurrent = 0 })
	opts := f.previewOpts("sess-workers")
	opts.Workers = 0
	pv, err := CreatePreview(plan, auth, opts, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if pv.Preview.Workers != DefaultWorkers() {
		t.Fatalf("default workers = %d, want %d", pv.Preview.Workers, DefaultWorkers())
	}

	one := f.planBytes(t, f.staticTask(t, "solo", testAction("a-solo", "test-read", action.KindProbe, "b.test", 443)))
	oneAuth := f.grantBytes(t, one, nil)
	pvOne, err := CreatePreview(one, oneAuth, opts, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if pvOne.Preview.Workers != 1 {
		t.Fatalf("single-task workers = %d, want 1", pvOne.Preview.Workers)
	}

	clampedPlan := f.planBytes(t,
		f.staticTask(t, "t1", testAction("a1", "test-read", action.KindProbe, "a.test", 443)),
		f.staticTask(t, "t2", testAction("a2", "test-read", action.KindProbe, "a.test", 444)),
	)
	clampedAuth := f.grantBytes(t, clampedPlan, func(g *grant.Grant) { g.MaxConcurrent = 1 })
	pvClamped, err := CreatePreview(clampedPlan, clampedAuth, opts, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if pvClamped.Preview.Workers != 1 {
		t.Fatalf("auto workers with max_concurrent=1 = %d, want 1", pvClamped.Preview.Workers)
	}
}

func TestInventoryImportVerifyAndTamper(t *testing.T) {
	f := newFixture(t)
	graphPath := filepath.Join(f.dir, "seed-graph.json")
	seed := `{
	  "nodes": [
	    {"id":"host:www.example.test","type":"Host","host":"www.example.test","first_seen":"test"},
	    {"id":"port:www.example.test:443/https","type":"Port","host":"www.example.test","port":443,"scheme":"https"}
	  ],
	  "edges": [
	    {"src":"host:www.example.test","rel":"has_port","dst":"port:www.example.test:443/https"}
	  ]
	}`
	if err := os.WriteFile(graphPath, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	inv, err := OpenInventory(f.inventory, "eng-1", true, f.now)
	if err != nil {
		t.Fatal(err)
	}
	nodes, edges, err := ImportGraphFile(inv, graphPath, "seed", f.now)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if nodes != 2 || edges != 1 {
		t.Fatalf("import counts = %d/%d", nodes, edges)
	}
	summary, issues, err := VerifyInventory(f.inventory, "eng-1")
	if err != nil || len(issues) != 0 {
		t.Fatalf("verify inventory: %v issues=%v", err, issues)
	}
	if summary.Nodes != 2 || summary.Edges != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	path, err := inv.Path("host:www.example.test", "port:www.example.test:443/https")
	if err != nil || len(path) != 2 || path[0] != "host:www.example.test" {
		t.Fatalf("inventory path = %v err=%v", path, err)
	}
	// Tamper graph snapshot.
	_, _, snapshotPath, _ := InventoryPaths(f.inventory)
	raw, err := os.ReadFile(snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	var snap GraphSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	snap.Nodes[0].Label = "tampered"
	tamperedRaw, _ := json.Marshal(snap)
	if err := os.WriteFile(snapshotPath, tamperedRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, issues, _ := VerifyInventory(f.inventory, "eng-1"); len(issues) == 0 {
		t.Fatal("tampered graph node content must be reported")
	}
	if err := inv.WriteGraphSnapshot(f.now); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"version":"1","nodes":[],"edges":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, issues, _ := VerifyInventory(f.inventory, "eng-1"); len(issues) == 0 {
		t.Fatal("tampered graph snapshot must be reported")
	}
	// Selector over imported nodes uses flat attributes.
	inv2, _ := OpenInventory(f.inventory, "eng-1", false, f.now)
	found, _ := inv2.Select(GraphSelector{NodeType: "Port", Where: map[string]string{"port": "443"}})
	if len(found) != 1 {
		t.Fatalf("selector found %d ports", len(found))
	}
}

func appPaths(f *fixture) app.Paths {
	return app.Paths{LedgerDir: f.ledger, EvidenceDir: f.evidence, Instruments: f.instr}
}

func TestSignedGrantAndExternalCheckpoint(t *testing.T) {
	f := newFixture(t)
	plan := f.planBytes(t, f.staticTask(t, "t1", testAction("a1", "test-read", action.KindProbe, "a.test", 443)))
	grantBytes := f.grantBytes(t, plan, nil)
	priv, pub, err := grant.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	g, err := grant.DecodeForSign(grantBytes)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := grant.SignGrant(g, priv)
	if err != nil {
		t.Fatal(err)
	}
	unsignedRaw := grantBytes
	signedRaw, _ := json.Marshal(signed)

	// Signed grant requires the trusted key at preview.
	opts := f.previewOpts("sess-sign")
	if _, err := CreatePreview(plan, signedRaw, opts, f.now); err == nil {
		t.Fatal("signed grant without trusted key must fail preview")
	}
	// Unsigned grant with trusted key is refused.
	optsKey := opts
	optsKey.TrustedKey = []byte(pub)
	if _, err := CreatePreview(plan, unsignedRaw, optsKey, f.now); err == nil {
		t.Fatal("unsigned grant with trusted key must fail preview")
	}
	// Tampered signed grant fails preview.
	tampered := g
	tampered.MaxActions++
	tamperedRaw, _ := json.Marshal(tampered)
	if _, err := CreatePreview(plan, tamperedRaw, optsKey, f.now); err == nil {
		t.Fatal("tampered signed grant must fail preview")
	}
	pv, err := CreatePreview(plan, signedRaw, optsKey, f.now)
	if err != nil {
		t.Fatalf("signed preview: %v", err)
	}
	t.Setenv("MEDJED_SWARM_SESSION", "sess-sign")
	if !pv.Preview.GrantSigned || pv.Preview.GrantSigner != grant.KeyID(pub) || pv.Preview.TrustedKey == "" {
		t.Fatalf("preview signature binding = %+v", pv.Preview)
	}
	run, err := StartPreview(f.state, pv.Preview.PreviewID, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if !run.GrantSigned || run.TrustedKey == "" {
		t.Fatalf("run signature binding = %+v", run)
	}
	sum, err := RunLocal(context.Background(), RunOptions{StateDir: f.state, RunID: run.RunID, Now: func() time.Time { return f.now }})
	if err != nil || sum.Result != ResultComplete {
		t.Fatalf("signed run: %+v err=%v", sum, err)
	}
	v, err := VerifyWithPublicKey(f.state, run.RunID, pub)
	if err != nil || v.Verdict != VerdictVerifiedComplete || v.Assurance["grant_signature"] != "pass" {
		t.Fatalf("signed verify = %+v err=%v", v, err)
	}
	if vNoKey, _ := Verify(f.state, run.RunID); vNoKey.Verdict != VerdictInvalid {
		t.Fatalf("signed verify without key should fail closed: %+v", vNoKey)
	}

	// External signed checkpoint.
	cp, err := CreateCheckpoint(f.state, run.RunID, priv, f.now)
	if err != nil {
		t.Fatalf("checkpoint create: %v", err)
	}
	cpRaw, _ := json.Marshal(cp)
	cres, err := VerifyCheckpoint(f.state, run.RunID, cpRaw, pub, f.now)
	if err != nil || !cres.OK || cres.Signature != "pass" {
		t.Fatalf("checkpoint verify = %+v err=%v", cres, err)
	}
	// Wrong key fails signature.
	_, otherPub, _ := grant.GenerateKey()
	if bad, _ := VerifyCheckpoint(f.state, run.RunID, cpRaw, otherPub, f.now); bad.OK || bad.Signature != "fail" {
		t.Fatalf("wrong checkpoint key = %+v", bad)
	}
	// Tampered checkpoint signature fails.
	cpTamper := cp
	cpTamper.Signature = strings.Repeat("A", len(cp.Signature))
	cpTamperRaw, _ := json.Marshal(cpTamper)
	if bad, _ := VerifyCheckpoint(f.state, run.RunID, cpTamperRaw, pub, f.now); bad.OK || bad.Signature != "fail" {
		t.Fatalf("tampered checkpoint = %+v", bad)
	}
	// Tampering a result file changes the computed results digest and must be detected.
	resPath := filepath.Join(f.state, "runs", run.RunID, "results", "t1.json")
	if err := os.WriteFile(resPath, []byte(`{"tampered":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if bad, err := VerifyCheckpoint(f.state, run.RunID, cpRaw, pub, f.now); err != nil || bad.OK {
		t.Fatalf("state mismatch checkpoint verify = %+v err=%v", bad, err)
	}
}

func TestAutoGrantDefaultAndReadOnly(t *testing.T) {
	f := newFixture(t)
	t.Setenv("MEDJED_SWARM_SESSION", "sess-auto")
	plan := f.planBytes(t, f.staticTask(t, "t1", testAction("a1", "test-read", action.KindProbe, "a.test", 443)))
	opts := f.previewOpts("sess-auto")
	opts.AutoGrant = true
	pv, err := CreatePreview(plan, nil, opts, f.now)
	if err != nil {
		t.Fatalf("auto-grant preview: %v", err)
	}
	if !pv.Preview.AutoGranted || pv.Preview.GrantID == "" {
		t.Fatalf("auto-grant binding = %+v", pv.Preview)
	}
	run, err := StartPreview(f.state, pv.Preview.PreviewID, f.now)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := RunLocal(context.Background(), RunOptions{StateDir: f.state, RunID: run.RunID, Now: func() time.Time { return f.now }})
	if err != nil || sum.Result != ResultComplete {
		t.Fatalf("auto-grant run: %+v err=%v", sum, err)
	}
	if v, err := Verify(f.state, run.RunID); err != nil || v.Verdict != VerdictVerifiedComplete {
		t.Fatalf("auto-grant verify: %+v err=%v", v, err)
	}
	// Read-only permission mode rejects plans with write tasks.
	writePlan := f.planBytes(t, f.staticTask(t, "tw", testAction("aw", "test-write", action.KindExploit, "a.test", 443)))
	optsReadOnly := f.previewOpts("sess-auto-ro")
	optsReadOnly.AutoGrant = true
	optsReadOnly.ReadOnly = true
	if _, err := CreatePreview(writePlan, nil, optsReadOnly, f.now); err == nil {
		t.Fatal("read-only permission mode must reject write tasks")
	}
	optsWrite := f.previewOpts("sess-auto-write")
	optsWrite.AutoGrant = true
	pvWrite, err := CreatePreview(writePlan, nil, optsWrite, f.now)
	if err != nil {
		t.Fatalf("write preview: %v", err)
	}
	t.Setenv("MEDJED_SWARM_SESSION", "sess-auto-write")
	if _, err := StartPreviewReadOnly(f.state, pvWrite.Preview.PreviewID, f.now, true); err == nil {
		t.Fatal("read-only start must reject a write preview")
	}
	t.Setenv("MEDJED_SWARM_SESSION", "sess-auto")
	// Read-only plan still auto-grants in read-only mode.
	if _, err := CreatePreview(plan, nil, optsReadOnly, f.now); err != nil {
		t.Fatalf("read-only auto-grant preview: %v", err)
	}
	// Auto-grant cannot be combined with a trusted key (unsigned auto grant).
	optsTrusted := opts
	_, pub, _ := grant.GenerateKey()
	optsTrusted.TrustedKey = []byte(pub)
	if _, err := CreatePreview(plan, nil, optsTrusted, f.now); err == nil {
		t.Fatal("auto-grant with trusted key must require an explicit signed grant")
	}
}

func TestPauseResumeTransitions(t *testing.T) {
	f := newFixture(t)
	plan := f.planBytes(t, f.staticTask(t, "t1", testAction("a1", "test-read", action.KindProbe, "a.test", 443)))
	auth := f.grantBytes(t, plan, nil)
	t.Setenv("MEDJED_SWARM_SESSION", "sess-pause")
	pv, err := CreatePreview(plan, auth, f.previewOpts("sess-pause"), f.now)
	if err != nil {
		t.Fatal(err)
	}
	run, err := StartPreview(f.state, pv.Preview.PreviewID, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Pause(f.state, run.RunID, f.now); err != nil {
		t.Fatalf("pause: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := RunLocal(context.Background(), RunOptions{StateDir: f.state, RunID: run.RunID, Now: func() time.Time { return f.now }})
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	var paused Run
	for time.Now().Before(deadline) {
		paused, err = LoadRun(f.state, run.RunID)
		if err == nil && paused.Status == StatusPaused {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if paused.Status != StatusPaused {
		t.Fatalf("run did not reach paused: %s", paused.Status)
	}
	if _, err := Resume(f.state, run.RunID, f.now); err != nil {
		t.Fatalf("resume: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("run did not finish after resume")
	}
	sum, err := BuildSummary(f.state, run.RunID)
	if err != nil || sum.Result != ResultComplete || sum.Counts.Ok != 1 {
		t.Fatalf("pause/resume summary = %+v err=%v", sum, err)
	}
}

func TestAutoGrantForEachIPOnlyNode(t *testing.T) {
	f := newFixture(t)
	inv, err := OpenInventory(f.inventory, "eng-1", true, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.UpsertNode(GraphNode{
		ID: "ip:10.0.0.5", Type: "ip", Label: "10.0.0.5",
		Provenance: Provenance{Source: "seed", At: f.now},
	}, f.now); err != nil {
		t.Fatal(err)
	}
	if err := inv.WriteGraphSnapshot(f.now); err != nil {
		t.Fatal(err)
	}
	fanout := Task{
		ID: "fan",
		ForEach: &ForEach{
			Select: GraphSelector{NodeType: "ip"},
			Max:    2,
			Action: ActionTemplate{Instrument: "test-read", Kind: action.KindProbe, Params: map[string]any{}, RequestedBy: "operator"},
		},
	}
	opts := f.previewOpts("sess-for-each-ip")
	opts.AutoGrant = true
	plan := f.planBytes(t, fanout)
	pv, err := CreatePreview(plan, nil, opts, f.now)
	if err != nil {
		t.Fatalf("auto-grant fan-out preview: %v", err)
	}
	t.Setenv("MEDJED_SWARM_SESSION", "sess-for-each-ip")
	run, err := StartPreview(f.state, pv.Preview.PreviewID, f.now)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := RunLocal(context.Background(), RunOptions{StateDir: f.state, RunID: run.RunID, Now: func() time.Time { return f.now }})
	if err != nil || sum.Result != ResultComplete || sum.Counts.Ok != 1 {
		t.Fatalf("ip-only fan-out summary = %+v err=%v", sum, err)
	}
}

func TestFanOutDependencyRejected(t *testing.T) {
	f := newFixture(t)
	fanout := Task{
		ID: "fan",
		ForEach: &ForEach{
			Select: GraphSelector{NodeType: "Host"},
			Max:    1,
			Action: ActionTemplate{Instrument: "test-read", Kind: action.KindProbe, Params: map[string]any{}, RequestedBy: "operator"},
		},
	}
	after := f.staticTask(t, "after", testAction("after", "test-read", action.KindProbe, "a.test", 443), "fan")
	if _, err := ValidatePlan(f.planBytes(t, fanout, after), appPaths(f)); err == nil {
		t.Fatal("dependency on a fan-out definition must be rejected")
	}
}

func TestLatestRunOrdersByCreatedAt(t *testing.T) {
	f := newFixture(t)
	sp := StatePaths{Root: f.state}
	for _, item := range []struct {
		id      string
		created time.Time
	}{
		{id: "run-zzzz", created: f.now},
		{id: "run-aaaa", created: f.now.Add(time.Hour)},
	} {
		if err := os.MkdirAll(sp.RunDir(item.id), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := writeJSON(sp.RunManifest(item.id), Run{
			Version: RunVersion, RunID: item.id, CreatedAt: item.created,
			Status: StatusFinished, Result: ResultComplete, Workers: 1, TimeoutSeconds: 30,
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := LatestRun(f.state)
	if err != nil || got.RunID != "run-aaaa" {
		t.Fatalf("latest run = %+v err=%v", got, err)
	}
}

func writePrunePreview(t *testing.T, f *fixture, id string, createdAt, expiresAt time.Time) {
	t.Helper()
	sp := StatePaths{Root: f.state}
	if err := os.MkdirAll(sp.PreviewCopyDir(id), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(filepath.Join(sp.PreviewCopyDir(id), "plan.json"), []byte(`{"plan":"copy"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(filepath.Join(sp.PreviewCopyDir(id), "authorization.json"), []byte(`{"auth":"copy"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := Preview{
		Version: PreviewVersion, PreviewID: id,
		CreatedAt: createdAt, ExpiresAt: expiresAt,
		PlanID: "plan-1", Engagement: "eng-1",
	}
	if err := writeJSON(sp.PreviewManifest(id), p); err != nil {
		t.Fatal(err)
	}
}

func writePruneRun(t *testing.T, f *fixture, id, status, previewID string, createdAt, finishedAt time.Time) {
	t.Helper()
	sp := StatePaths{Root: f.state}
	for _, dir := range []string{sp.RunDir(id), sp.RunResultsDir(id), sp.RunLocksDir(id), sp.RunControlDir(id)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	run := Run{
		Version: RunVersion, RunID: id, PreviewID: previewID,
		CreatedAt: createdAt, FinishedAt: finishedAt,
		Status: status, Result: ResultComplete, Workers: 1, TimeoutSeconds: 30,
	}
	if err := writeJSON(sp.RunManifest(id), run); err != nil {
		t.Fatal(err)
	}
}

func TestPruneExpiredPreviewsKeepLiveAndReferenced(t *testing.T) {
	f := newFixture(t)
	now := f.now
	sp := StatePaths{Root: f.state}
	writePrunePreview(t, f, "pv-expired", now.Add(-2*time.Hour), now.Add(-time.Hour))
	writePrunePreview(t, f, "pv-grace", now.Add(-16*time.Minute), now.Add(-2*time.Minute))
	writePrunePreview(t, f, "pv-live", now, now.Add(PreviewTTL))
	writePrunePreview(t, f, "pv-ref", now.Add(-2*time.Hour), now.Add(-time.Hour))
	writePruneRun(t, f, "run-ref", StatusFinished, "pv-ref", now.Add(-time.Hour), now.Add(-time.Hour))

	expected := pathBytes(sp.PreviewCopyDir("pv-expired")) + pathBytes(sp.PreviewManifest("pv-expired"))
	report, err := PruneState(f.state, DefaultPruneOptions(now))
	if err != nil {
		t.Fatal(err)
	}
	if report.PreviewsRemoved != 1 || report.RunsRemoved != 0 {
		t.Fatalf("prune report = %+v", report)
	}
	if report.BytesReclaimed != expected {
		t.Fatalf("bytes reclaimed = %d, want %d", report.BytesReclaimed, expected)
	}
	if report.SkippedReferenced != 1 || report.SkippedUnexpired != 2 {
		t.Fatalf("skipped counts = %+v", report)
	}
	if _, err := os.Stat(sp.PreviewManifest("pv-expired")); !os.IsNotExist(err) {
		t.Fatalf("expired preview manifest still exists: %v", err)
	}
	if _, err := os.Stat(sp.PreviewCopyDir("pv-expired")); !os.IsNotExist(err) {
		t.Fatalf("expired preview copy dir still exists: %v", err)
	}
	for _, id := range []string{"pv-grace", "pv-live", "pv-ref"} {
		if _, err := os.Stat(sp.PreviewManifest(id)); err != nil {
			t.Fatalf("preview %s manifest removed: %v", id, err)
		}
		if _, err := os.Stat(sp.PreviewCopyDir(id)); err != nil {
			t.Fatalf("preview %s copy removed: %v", id, err)
		}
	}
	if _, err := os.Stat(sp.RunDir("run-ref")); err != nil {
		t.Fatalf("referencing run removed: %v", err)
	}
}

func TestPruneRunsTerminalNonterminalPinnedAndActive(t *testing.T) {
	f := newFixture(t)
	now := f.now
	sp := StatePaths{Root: f.state}
	oldCreated := now.Add(-40 * 24 * time.Hour)
	oldFinished := now.Add(-31 * 24 * time.Hour)

	writePruneRun(t, f, "run-old-fin", StatusFinished, "", oldCreated, oldFinished)
	if err := os.WriteFile(filepath.Join(sp.RunDir("run-old-fin"), "results", "t1.json"), []byte(`{"status":"ok"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	writePruneRun(t, f, "run-old-cancel", StatusCancelled, "", oldCreated, oldFinished)
	writePruneRun(t, f, "run-old-deny", StatusDenied, "", oldCreated, oldFinished)
	writePruneRun(t, f, "run-old-created", StatusFinished, "", oldFinished, time.Time{})
	writePruneRun(t, f, "run-recent", StatusFinished, "", now.Add(-48*time.Hour), now.Add(-24*time.Hour))
	writePruneRun(t, f, "run-paused", StatusPaused, "", oldCreated, oldFinished)
	writePruneRun(t, f, "run-queued", StatusQueued, "", oldCreated, time.Time{})
	writePruneRun(t, f, "run-running", StatusRunning, "", oldCreated, oldFinished)
	writePruneRun(t, f, "run-keep-upper", StatusFinished, "", oldCreated, oldFinished)
	if err := os.WriteFile(filepath.Join(sp.RunDir("run-keep-upper"), "KEEP"), []byte("pin\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writePruneRun(t, f, "run-keep-lower", StatusFinished, "", oldCreated, oldFinished)
	if err := os.WriteFile(filepath.Join(sp.RunDir("run-keep-lower"), "keep"), []byte("pin\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sp.RunDir("run-malformed"), 0o700); err != nil {
		t.Fatal(err)
	}
	writePruneRun(t, f, "run-locked", StatusFinished, "", oldCreated, oldFinished)
	unlock, err := lockFile(sp.RunStateLock("run-locked"))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	writePruneRun(t, f, "run-active", StatusRunning, "", oldCreated, time.Time{})
	activeTemp := filepath.Join(sp.RunDir("run-active"), ".tmp-keepme")
	if err := os.WriteFile(activeTemp, []byte("active-temp"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(activeTemp, oldCreated, oldCreated); err != nil {
		t.Fatal(err)
	}
	// Shared audit/store directories must never be touched.
	sharedFiles := []string{
		"evidence/aa/bb", "ledger/eng-1.jsonl", "inventory/eng-1/graph.json", "auth-consumed/rec.json",
	}
	for _, rel := range sharedFiles {
		p := filepath.Join(f.state, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("audit"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	expected := int64(0)
	for _, id := range []string{"run-old-fin", "run-old-cancel", "run-old-deny", "run-old-created"} {
		expected += pathBytes(sp.RunDir(id))
	}
	report, err := PruneState(f.state, DefaultPruneOptions(now))
	if err != nil {
		t.Fatal(err)
	}
	if report.RunsRemoved != 4 || report.PreviewsRemoved != 0 {
		t.Fatalf("prune report = %+v", report)
	}
	if report.BytesReclaimed != expected {
		t.Fatalf("bytes reclaimed = %d, want %d", report.BytesReclaimed, expected)
	}
	if report.SkippedPinned < 2 || report.SkippedActive < 5 || report.SkippedMalformed < 1 {
		t.Fatalf("skipped counts = %+v", report)
	}
	for _, id := range []string{"run-old-fin", "run-old-cancel", "run-old-deny", "run-old-created"} {
		if _, err := os.Stat(sp.RunDir(id)); !os.IsNotExist(err) {
			t.Fatalf("pruned run %s still exists: %v", id, err)
		}
	}
	for _, id := range []string{"run-recent", "run-paused", "run-queued", "run-running", "run-keep-upper", "run-keep-lower", "run-malformed", "run-locked", "run-active"} {
		if _, err := os.Stat(sp.RunDir(id)); err != nil {
			t.Fatalf("kept run %s removed: %v", id, err)
		}
	}
	for _, marker := range []string{"run-keep-upper/KEEP", "run-keep-lower/keep"} {
		if _, err := os.Stat(filepath.Join(f.state, "runs", filepath.FromSlash(marker))); err != nil {
			t.Fatalf("keep marker %s removed: %v", marker, err)
		}
	}
	if _, err := os.Stat(activeTemp); err != nil {
		t.Fatalf("active run temp file touched: %v", err)
	}
	if _, err := os.Stat(sp.RunStateLock("run-locked")); err != nil {
		t.Fatalf("held lock file removed: %v", err)
	}
	for _, rel := range sharedFiles {
		if _, err := os.Stat(filepath.Join(f.state, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("shared store file %s removed: %v", rel, err)
		}
	}
}

func TestPruneDryRunAndStaleTemps(t *testing.T) {
	f := newFixture(t)
	now := f.now
	sp := StatePaths{Root: f.state}
	writePrunePreview(t, f, "pv-old", now.Add(-2*time.Hour), now.Add(-time.Hour))
	writePruneRun(t, f, "run-old", StatusFinished, "", now.Add(-40*24*time.Hour), now.Add(-31*24*time.Hour))
	writePruneRun(t, f, "run-keep-recent", StatusFinished, "", now.Add(-48*time.Hour), now.Add(-24*time.Hour))

	staleRootTemp := filepath.Join(f.state, ".tmp-stale-root")
	freshRootTemp := filepath.Join(f.state, ".tmp-fresh-root")
	staleRunTemp := filepath.Join(sp.RunDir("run-keep-recent"), ".tmp-stale-run")
	for _, item := range []struct {
		path string
		age  time.Duration
		body string
	}{
		{staleRootTemp, 48 * time.Hour, "stale-root"},
		{freshRootTemp, 0, "fresh-root"},
		{staleRunTemp, 48 * time.Hour, "stale-run"},
	} {
		if err := os.WriteFile(item.path, []byte(item.body), 0o600); err != nil {
			t.Fatal(err)
		}
		tm := now.Add(-item.age)
		if err := os.Chtimes(item.path, tm, tm); err != nil {
			t.Fatal(err)
		}
	}
	staleTempDir := filepath.Join(sp.PreviewsDir(), ".tmp-stale-dir")
	if err := os.MkdirAll(staleTempDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(staleTempDir, now.Add(-48*time.Hour), now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	lockedTempDir := filepath.Join(sp.RunsDir(), ".tmp-locked-dir")
	if err := os.MkdirAll(lockedTempDir, 0o700); err != nil {
		t.Fatal(err)
	}
	lockedTempLock := filepath.Join(lockedTempDir, "state.lock")
	if err := os.WriteFile(lockedTempLock, []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(lockedTempDir, now.Add(-48*time.Hour), now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	opt := PruneOptions{Now: now, PreviewGrace: 5 * time.Minute, RunRetention: 30 * 24 * time.Hour, DryRun: true}
	dry, err := PruneState(f.state, opt)
	if err != nil {
		t.Fatal(err)
	}
	if !dry.DryRun || dry.PreviewsRemoved != 1 || dry.RunsRemoved != 1 || dry.TempFilesRemoved != 2 || dry.TempDirsRemoved != 1 {
		t.Fatalf("dry-run report = %+v", dry)
	}
	if dry.BytesReclaimed <= 0 || len(dry.RemovedPaths) == 0 {
		t.Fatalf("dry-run discovery empty = %+v", dry)
	}
	for _, p := range []string{
		sp.PreviewManifest("pv-old"), sp.PreviewCopyDir("pv-old"), sp.RunDir("run-old"),
		staleRootTemp, staleRunTemp, staleTempDir, lockedTempLock,
	} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("dry-run deleted %s: %v", p, err)
		}
	}
	opt.DryRun = false
	report, err := PruneState(f.state, opt)
	if err != nil {
		t.Fatal(err)
	}
	if report.PreviewsRemoved != 1 || report.RunsRemoved != 1 || report.TempFilesRemoved != 2 || report.TempDirsRemoved != 1 {
		t.Fatalf("prune report = %+v", report)
	}
	for _, p := range []string{
		sp.PreviewManifest("pv-old"), sp.PreviewCopyDir("pv-old"), sp.RunDir("run-old"),
		staleRootTemp, staleRunTemp, staleTempDir,
	} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("candidate still exists %s: %v", p, err)
		}
	}
	if _, err := os.Stat(freshRootTemp); err != nil {
		t.Fatalf("fresh temp removed: %v", err)
	}
	if _, err := os.Stat(lockedTempLock); err != nil {
		t.Fatalf("lock file inside temp dir removed: %v", err)
	}
	if _, err := os.Stat(sp.RunDir("run-keep-recent")); err != nil {
		t.Fatalf("retained run removed: %v", err)
	}
}

func TestPruneAutoSweepOnPreviewCreation(t *testing.T) {
	f := newFixture(t)
	now := f.now
	sp := StatePaths{Root: f.state}
	writePrunePreview(t, f, "pv-stale", now.Add(-2*time.Hour), now.Add(-time.Hour))
	writePruneRun(t, f, "run-stale", StatusFinished, "", now.Add(-40*24*time.Hour), now.Add(-31*24*time.Hour))
	writePrunePreview(t, f, "pv-active-ref", now.Add(-2*time.Hour), now.Add(-time.Hour))
	writePruneRun(t, f, "run-paused", StatusPaused, "pv-active-ref", now.Add(-40*24*time.Hour), time.Time{})

	plan := f.planBytes(t, f.staticTask(t, "t1", testAction("a1", "test-read", action.KindProbe, "a.test", 443)))
	auth := f.grantBytes(t, plan, nil)
	pv, err := CreatePreview(plan, auth, f.previewOpts("sess-prune-auto"), now)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if _, err := os.Stat(sp.PreviewManifest("pv-stale")); !os.IsNotExist(err) {
		t.Fatalf("auto-sweep did not prune stale preview: %v", err)
	}
	if _, err := os.Stat(sp.RunDir("run-stale")); !os.IsNotExist(err) {
		t.Fatalf("auto-sweep did not prune old terminal run: %v", err)
	}
	if _, err := os.Stat(sp.PreviewManifest("pv-active-ref")); err != nil {
		t.Fatalf("referenced preview removed: %v", err)
	}
	if _, err := os.Stat(sp.RunDir("run-paused")); err != nil {
		t.Fatalf("paused run removed: %v", err)
	}
	if _, err := os.Stat(sp.PreviewManifest(pv.Preview.PreviewID)); err != nil {
		t.Fatalf("new preview removed: %v", err)
	}
}

func TestPruneAutoSweepOnStartPreview(t *testing.T) {
	f := newFixture(t)
	now := f.now
	sp := StatePaths{Root: f.state}
	t.Setenv("MEDJED_SWARM_SESSION", "sess-prune-start")
	plan := f.planBytes(t, f.staticTask(t, "t1", testAction("a1", "test-read", action.KindProbe, "a.test", 443)))
	auth := f.grantBytes(t, plan, nil)
	pv, err := CreatePreview(plan, auth, f.previewOpts("sess-prune-start"), now)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	writePrunePreview(t, f, "pv-old-start", now.Add(-2*time.Hour), now.Add(-time.Hour))
	writePruneRun(t, f, "run-old-start", StatusFinished, "", now.Add(-40*24*time.Hour), now.Add(-31*24*time.Hour))
	run, err := StartPreview(f.state, pv.Preview.PreviewID, now)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := os.Stat(sp.PreviewManifest("pv-old-start")); !os.IsNotExist(err) {
		t.Fatalf("auto-sweep on start did not prune stale preview: %v", err)
	}
	if _, err := os.Stat(sp.RunDir("run-old-start")); !os.IsNotExist(err) {
		t.Fatalf("auto-sweep on start did not prune old run: %v", err)
	}
	if _, err := os.Stat(sp.RunDir(run.RunID)); err != nil {
		t.Fatalf("started run removed: %v", err)
	}
	if _, err := os.Stat(sp.PreviewManifest(pv.Preview.PreviewID)); err != nil {
		t.Fatalf("started preview removed: %v", err)
	}
}
