package swarm

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"medjed.dev/kernel/internal/action"
	"medjed.dev/kernel/internal/app"
	"medjed.dev/kernel/internal/grant"
	"medjed.dev/kernel/internal/instrument"
)

// RunOptions bounds a local worker pool.
type RunOptions struct {
	StateDir string
	RunID    string
	Workers  int
	Now      func() time.Time
}

// TaskCounts are mutually exclusive task states.
type TaskCounts struct {
	Total         int `json:"total"`
	Ok            int `json:"ok"`
	Expanded      int `json:"expanded"`
	Failed        int `json:"failed"`
	Denied        int `json:"denied"`
	Blocked       int `json:"blocked"`
	Error         int `json:"error"`
	Cancelled     int `json:"cancelled"`
	Running       int `json:"running"`
	Pending       int `json:"pending"`
	Indeterminate int `json:"indeterminate"`
}

// TaskView is the operator-visible state of one plan task or instance.
type TaskView struct {
	TaskID          string `json:"task_id"`
	DefinitionID    string `json:"definition_id,omitempty"`
	NodeID          string `json:"node_id,omitempty"`
	ActionID        string `json:"action_id,omitempty"`
	Kind            string `json:"kind,omitempty"`
	Instrument      string `json:"instrument,omitempty"`
	Host            string `json:"host,omitempty"`
	Port            int    `json:"port,omitempty"`
	Reversibility   string `json:"reversibility,omitempty"`
	Discipline      string `json:"discipline,omitempty"`
	State           string `json:"state"`
	Verdict         string `json:"verdict,omitempty"`
	Checker         string `json:"checker,omitempty"`
	Reason          string `json:"reason,omitempty"`
	ExitCode        int    `json:"exit_code,omitempty"`
	TimedOut        bool   `json:"timed_out,omitempty"`
	AttemptID       string `json:"attempt_id,omitempty"`
	StdoutDigest    string `json:"stdout_digest,omitempty"`
	StderrDigest    string `json:"stderr_digest,omitempty"`
	StdinDigest     string `json:"stdin_digest,omitempty"`
	Ledger          string `json:"ledger,omitempty"`
	Worker          string `json:"worker,omitempty"`
	AuthorizationID string `json:"authorization_id,omitempty"`
	Error           string `json:"error,omitempty"`
}

// RunSummary is the bounded status/result view.
type RunSummary struct {
	RunID        string     `json:"run_id"`
	PreviewID    string     `json:"preview_id"`
	SessionID    string     `json:"session_id,omitempty"`
	PlanID       string     `json:"plan_id"`
	Engagement   string     `json:"engagement"`
	Status       string     `json:"status"`
	Result       string     `json:"result"`
	CreatedAt    time.Time  `json:"created_at"`
	StartedAt    time.Time  `json:"started_at,omitempty"`
	FinishedAt   time.Time  `json:"finished_at,omitempty"`
	Workers      int        `json:"workers"`
	Counts       TaskCounts `json:"counts"`
	Tasks        []TaskView `json:"tasks"`
	LedgerDir    string     `json:"ledger_dir"`
	EvidenceDir  string     `json:"evidence_dir"`
	InventoryDir string     `json:"inventory_dir,omitempty"`
	Continuation string     `json:"continuation"`
}

type poolState struct {
	sp        StatePaths
	runID     string
	paths     app.Paths
	authBytes []byte
	inv       *Inventory
	vp        ValidatedPlan
	run       Run
	nowFn     func() time.Time

	mu           sync.Mutex
	results      map[string]TaskResult
	attempted    map[string]bool
	active       map[string]bool
	activeCount  int
	runtimeTasks []*runtimeTask
	byID         map[string]*runtimeTask
	defs         []ValidatedTask
}

// RunLocal executes one run with a local worker pool. It never adds tasks
// outside operator-issued fan-out rules, never retries an orphaned attempt and
// never follows up after completion.
func RunLocal(ctx context.Context, opt RunOptions) (RunSummary, error) {
	if strings.TrimSpace(opt.StateDir) == "" || strings.TrimSpace(opt.RunID) == "" {
		return RunSummary{}, fmt.Errorf("swarm run: state directory and run id are required")
	}
	stateDir, err := filepath.Abs(opt.StateDir)
	if err != nil {
		return RunSummary{}, fmt.Errorf("swarm run: %w", err)
	}
	nowFn := opt.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	sp := StatePaths{Root: stateDir}
	run, err := LoadRun(stateDir, opt.RunID)
	if err != nil {
		return RunSummary{}, err
	}
	if err := validateSessionBinding(run); err != nil {
		return RunSummary{}, err
	}
	if run.Status == StatusFinished || run.Status == StatusCancelled || run.Status == StatusDenied {
		return BuildSummary(stateDir, opt.RunID)
	}
	planBytes, err := os.ReadFile(sp.RunPlan(opt.RunID))
	if err != nil {
		return RunSummary{}, fmt.Errorf("swarm run: plan copy: %w", err)
	}
	authBytes, err := os.ReadFile(sp.RunAuthorization(opt.RunID))
	if err != nil {
		return RunSummary{}, fmt.Errorf("swarm run: authorization copy: %w", err)
	}
	if sha256Hex(planBytes) != run.PlanDigest {
		return RunSummary{}, fmt.Errorf("swarm run: plan copy digest mismatch")
	}
	if sha256Hex(authBytes) != run.AuthorizationDigest {
		return RunSummary{}, fmt.Errorf("swarm run: authorization copy digest mismatch")
	}
	paths := app.Paths{LedgerDir: run.LedgerDir, EvidenceDir: run.EvidenceDir, Instruments: run.InstrumentsDir}
	vp, err := ValidatePlan(planBytes, paths)
	if err != nil {
		return RunSummary{}, err
	}
	if vp.Digest != run.PlanDigest {
		return RunSummary{}, fmt.Errorf("swarm run: plan digest mismatch")
	}
	if run.ReadOnly && vp.WriteTasks > 0 {
		return denyRun(sp, opt.RunID, nowFn(), fmt.Errorf("run is read-only; plan has %d write task(s)", vp.WriteTasks))
	}
	g, err := grant.DecodeAt(authBytes, nowFn())
	if err != nil {
		return denyRun(sp, opt.RunID, nowFn(), err)
	}
	if g.PlanDigest != vp.Digest || g.Digest() != run.GrantDigest || g.ID != run.GrantID || g.Engagement != run.Engagement {
		return denyRun(sp, opt.RunID, nowFn(), fmt.Errorf("grant binding does not match the run"))
	}
	var trustedPub ed25519.PublicKey
	if run.TrustedKey != "" {
		raw, derr := base64.StdEncoding.DecodeString(run.TrustedKey)
		if derr != nil || len(raw) != ed25519.PublicKeySize {
			return denyRun(sp, opt.RunID, nowFn(), fmt.Errorf("trusted public key in run manifest is invalid"))
		}
		trustedPub = ed25519.PublicKey(raw)
	}
	if run.GrantSigned {
		if len(trustedPub) == 0 {
			return denyRun(sp, opt.RunID, nowFn(), fmt.Errorf("signed grant requires a trusted public key"))
		}
		if serr := grant.VerifySignature(g, trustedPub); serr != nil {
			return denyRun(sp, opt.RunID, nowFn(), serr)
		}
	} else if len(trustedPub) > 0 {
		return denyRun(sp, opt.RunID, nowFn(), fmt.Errorf("trusted public key configured but grant is unsigned"))
	}
	if (g.Signature != "") != run.GrantSigned || g.Signer != run.GrantSigner {
		return denyRun(sp, opt.RunID, nowFn(), fmt.Errorf("grant signature metadata does not match the run manifest"))
	}
	workers := opt.Workers
	if workers == 0 {
		workers = run.Workers
	}
	if workers < 1 {
		workers = defaultWorkersFor(vp)
	}
	if workers > MaxWorkers {
		return RunSummary{}, fmt.Errorf("swarm run: workers must be 1..%d", MaxWorkers)
	}
	if g.MaxConcurrent > 0 && workers > g.MaxConcurrent {
		return denyRun(sp, opt.RunID, nowFn(), fmt.Errorf("workers %d exceeds grant max_concurrent %d", workers, g.MaxConcurrent))
	}
	if fileExists(sp.RunCancelMarker(opt.RunID)) {
		if _, err := UpdateRun(sp, opt.RunID, func(r *Run) error {
			r.Status = StatusCancelled
			r.Result = ResultNone
			r.FinishedAt = nowFn().UTC()
			return nil
		}); err != nil {
			return RunSummary{}, err
		}
		_ = AppendEvent(sp, opt.RunID, Event{Type: "run.cancelled", Actor: "supervisor", Detail: "cancelled before start", At: nowFn()})
		return BuildSummary(stateDir, opt.RunID)
	}
	inv, err := OpenInventory(run.InventoryDir, run.Engagement, true, nowFn())
	if err != nil {
		return RunSummary{}, fmt.Errorf("swarm run: inventory: %w", err)
	}
	if err := SeedRunInventory(inv, opt.RunID, vp, nowFn()); err != nil {
		return RunSummary{}, fmt.Errorf("swarm run: seed inventory: %w", err)
	}
	run, err = UpdateRun(sp, opt.RunID, func(r *Run) error {
		if r.Status == StatusCancelled || r.Status == StatusFinished || r.Status == StatusDenied {
			return nil
		}
		if r.Status == StatusPausing || r.Status == StatusPaused || fileExists(sp.RunPauseMarker(opt.RunID)) {
			r.Status = StatusPaused
		} else {
			r.Status = StatusRunning
		}
		if r.StartedAt.IsZero() {
			r.StartedAt = nowFn().UTC()
		}
		r.SupervisorPID = os.Getpid()
		return nil
	})
	if err != nil {
		return RunSummary{}, err
	}
	if run.Status == StatusCancelled || run.Status == StatusFinished || run.Status == StatusDenied {
		return BuildSummary(stateDir, opt.RunID)
	}
	_ = AppendEvent(sp, opt.RunID, Event{Type: "run.started", Actor: "supervisor", Detail: fmt.Sprintf("workers=%d", workers), At: nowFn()})

	loadedResults, err := loadRunResults(sp, opt.RunID)
	if err != nil {
		return RunSummary{}, err
	}
	attempted, err := loadAttemptedAll(sp, opt.RunID)
	if err != nil {
		return RunSummary{}, err
	}
	pool := &poolState{
		sp: sp, runID: opt.RunID, paths: paths, authBytes: authBytes, inv: inv,
		vp: vp, run: run, nowFn: nowFn,
		results: loadedResults, attempted: attempted,
		active: map[string]bool{}, byID: map[string]*runtimeTask{},
	}
	for _, task := range vp.Tasks {
		if task.ForEach != nil {
			pool.defs = append(pool.defs, task)
			continue
		}
		rt := runtimeTask{
			ID: task.ID, Action: task.Action, RawAction: task.RawAction,
			ActionDigest: task.ActionDigest, Entry: task.Entry,
			DependsOn: task.DependsOn, TimeoutSeconds: task.TimeoutSeconds,
			ReadOnly: task.ReadOnly, Discipline: task.Discipline,
			Requires: task.Requires, Emit: task.Emit,
		}
		pool.addRuntime(&rt)
	}
	instances, err := sortedInstanceRecords(sp, opt.RunID)
	if err != nil {
		return RunSummary{}, err
	}
	for _, inst := range instances {
		rt, err := instanceRuntime(inst, vp, paths)
		if err != nil {
			return RunSummary{}, err
		}
		pool.addRuntime(&rt)
	}

	stopWatcher := make(chan struct{})
	go watchControl(ctx, sp, opt.RunID, nowFn, workers, stopWatcher)

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			workerID := fmt.Sprintf("local-%d-%d-%d", os.Getpid(), index+1, time.Now().UnixNano()%1000000)
			for {
				if ctx.Err() != nil || fileExists(sp.RunCancelMarker(opt.RunID)) {
					return
				}
				if fileExists(sp.RunPauseMarker(opt.RunID)) {
					pool.mu.Lock()
					idle := pool.activeCount == 0
					pool.mu.Unlock()
					if idle {
						_, _ = UpdateRun(sp, opt.RunID, func(r *Run) error {
							if r.Status == StatusPausing {
								r.Status = StatusPaused
							}
							return nil
						})
					}
					time.Sleep(100 * time.Millisecond)
					continue
				}
				pool.mu.Lock()
				changed, expErr := pool.expandReadyLocked(workerID)
				if expErr != nil {
					pool.mu.Unlock()
					time.Sleep(50 * time.Millisecond)
					continue
				}
				if changed {
					pool.mu.Unlock()
					continue
				}
				chosen, blocked, blockedReason := pool.pickLocked()
				if blocked != nil {
					pool.attempted[blocked.ID] = true
					pool.active[blocked.ID] = true
					pool.activeCount++
					pool.mu.Unlock()
					res := TaskResult{
						Version: ResultVersion, TaskID: blocked.ID,
						ActionID: blocked.Action.ID, ActionDigest: blocked.ActionDigest,
						Status: "blocked", Reason: blockedReason, Worker: "coordinator",
						Discipline: blocked.Discipline,
						StartedAt:  nowFn().UTC(), FinishedAt: nowFn().UTC(),
					}
					_ = IngestTaskResult(inv, opt.RunID, *blocked, res, nowFn())
					_ = pool.finishTask(blocked, res, blockedReason)
					continue
				}
				if chosen != nil {
					pool.attempted[chosen.ID] = true
					pool.active[chosen.ID] = true
					pool.activeCount++
					pool.mu.Unlock()
					res := executeTask(ctx, sp, opt.RunID, authBytes, []byte(trustedPub), *chosen, workerID, nowFn)
					if err := IngestTaskResult(inv, opt.RunID, *chosen, res, nowFn()); err != nil {
						res.Status = "error"
						res.Error = "inventory ingest: " + err.Error()
					}
					if res.Status == "ok" {
						if err := ApplyEmit(inv, opt.RunID, *chosen, res, nowFn()); err != nil {
							res.Status = "error"
							res.Error = "emit: " + err.Error()
						}
					}
					_ = pool.finishTask(chosen, res, "")
					continue
				}
				if pool.activeCount == 0 {
					if pool.markStuckLocked(workerID) {
						pool.mu.Unlock()
						continue
					}
					pending := false
					for _, t := range pool.runtimeTasks {
						if _, done := pool.results[t.ID]; !done && !pool.attempted[t.ID] {
							pending = true
							break
						}
					}
					for _, def := range pool.defs {
						if _, done := pool.results[def.ID]; !done {
							pending = true
							break
						}
					}
					if !pending {
						pool.mu.Unlock()
						return
					}
				}
				pool.mu.Unlock()
				time.Sleep(50 * time.Millisecond)
			}
		}(i)
	}
	wg.Wait()
	close(stopWatcher)

	finalStatus := StatusFinished
	if fileExists(sp.RunCancelMarker(opt.RunID)) {
		finalStatus = StatusCancelled
	}
	summary, err := BuildSummary(stateDir, opt.RunID)
	if err != nil {
		return RunSummary{}, err
	}
	result := classifyResult(summary.Counts, finalStatus)
	if _, err := UpdateRun(sp, opt.RunID, func(r *Run) error {
		r.Status = finalStatus
		r.Result = result
		r.FinishedAt = nowFn().UTC()
		return nil
	}); err != nil {
		return RunSummary{}, err
	}
	_ = inv.WriteGraphSnapshot(nowFn())
	_ = AppendEvent(sp, opt.RunID, Event{Type: "run.finished", Actor: "supervisor", Detail: finalStatus + "/" + result, At: nowFn()})
	return BuildSummary(stateDir, opt.RunID)
}

func validateSessionBinding(run Run) error {
	envSession := strings.TrimSpace(os.Getenv("MEDJED_SWARM_SESSION"))
	if run.SessionID != "" {
		if run.SessionID != envSession {
			return fmt.Errorf("swarm run: session binding mismatch (run=%q env=%q)", run.SessionID, envSession)
		}
		return nil
	}
	if envSession != "" {
		return fmt.Errorf("swarm run: session binding mismatch (run=%q env=%q)", run.SessionID, envSession)
	}
	return nil
}

func (p *poolState) addRuntime(rt *runtimeTask) {
	if _, exists := p.byID[rt.ID]; exists {
		return
	}
	p.runtimeTasks = append(p.runtimeTasks, rt)
	p.byID[rt.ID] = rt
}

func instanceRuntime(inst Instance, vp ValidatedPlan, paths app.Paths) (runtimeTask, error) {
	if inst.Version != InstanceVersion {
		return runtimeTask{}, fmt.Errorf("swarm instance %s: unsupported version", inst.InstanceID)
	}
	prepared, err := app.Prepare(paths, inst.Action)
	if err != nil {
		return runtimeTask{}, fmt.Errorf("swarm instance %s: %w", inst.InstanceID, err)
	}
	if prepared.Action.ID != inst.ActionID || prepared.Action.Digest() != inst.ActionDigest {
		return runtimeTask{}, fmt.Errorf("swarm instance %s: action binding mismatch", inst.InstanceID)
	}
	var emit *EmitSpec
	discipline := inst.Discipline
	for _, d := range vp.Tasks {
		if d.ID == inst.DefinitionID {
			emit = d.Emit
			if discipline == "" {
				discipline = d.Discipline
			}
			break
		}
	}
	return runtimeTask{
		ID: inst.InstanceID, DefinitionID: inst.DefinitionID, NodeID: inst.NodeID,
		Action: prepared.Action, RawAction: append([]byte(nil), inst.Action...),
		ActionDigest: inst.ActionDigest, Entry: prepared.Entry,
		TimeoutSeconds: inst.TimeoutSeconds, ReadOnly: prepared.Entry.Reversibility == instrument.Read,
		Discipline: discipline, Emit: emit,
	}, nil
}

// expandReadyLocked evaluates fan-out definitions against the current shared
// inventory. Expansion is deterministic and bounded by the operator's Max.
func (p *poolState) expandReadyLocked(workerID string) (bool, error) {
	changed := false
	for _, def := range p.defs {
		if _, done := p.results[def.ID]; done {
			continue
		}
		depsReady := true
		depFailed := ""
		for _, dep := range def.DependsOn {
			dr, ok := p.results[dep]
			if !ok {
				depsReady = false
				break
			}
			if dr.Status != "ok" {
				depFailed = fmt.Sprintf("dependency %s ended with %s", dep, dr.Status)
				break
			}
		}
		if depFailed != "" {
			p.writeBlockedDefLocked(def, depFailed, workerID)
			changed = true
			continue
		}
		if !depsReady {
			continue
		}
		ok, err := p.requirementsOKLocked(def.Requires)
		if err != nil {
			p.writeErrorDefLocked(def, err.Error(), workerID)
			changed = true
			continue
		}
		if !ok {
			continue
		}
		nodes, err := p.inv.Select(def.ForEach.Select)
		if err != nil {
			p.writeErrorDefLocked(def, err.Error(), workerID)
			changed = true
			continue
		}
		if len(nodes) > def.ForEach.Max {
			p.writeErrorDefLocked(def, fmt.Sprintf("selector matched %d nodes, exceeding max %d", len(nodes), def.ForEach.Max), workerID)
			changed = true
			continue
		}
		type built struct {
			inst Instance
			rt   runtimeTask
		}
		var builtList []built
		now := p.nowFn().UTC()
		buildFailed := ""
		for _, node := range nodes {
			instID := deriveInstanceID(def.ID, node.ID)
			if _, exists := p.byID[instID]; exists {
				continue
			}
			target, err := TargetFromNode(node)
			if err != nil {
				buildFailed = err.Error()
				break
			}
			act := action.Action{
				ID: instID, Engagement: p.vp.Plan.Engagement,
				Instrument: def.ForEach.Action.Instrument, Kind: def.ForEach.Action.Kind,
				Target: target, Params: def.ForEach.Action.Params,
				RequestedBy: def.ForEach.Action.RequestedBy,
			}
			raw, err := json.Marshal(act)
			if err != nil {
				buildFailed = err.Error()
				break
			}
			prepared, err := app.Prepare(p.paths, raw)
			if err != nil {
				buildFailed = err.Error()
				break
			}
			digest := prepared.Action.Digest()
			inst := Instance{
				Version: InstanceVersion, InstanceID: instID, DefinitionID: def.ID,
				NodeID: node.ID, Action: raw, ActionID: prepared.Action.ID,
				ActionDigest: digest, Kind: string(prepared.Action.Kind),
				Instrument: prepared.Entry.Name, Host: prepared.Action.Target.Host,
				Port: prepared.Action.Target.Port, Scheme: prepared.Action.Target.Scheme,
				Reversibility:  string(prepared.Entry.Reversibility),
				TimeoutSeconds: def.TimeoutSeconds, Discipline: def.Discipline, CreatedAt: now,
			}
			rt := runtimeTask{
				ID: instID, DefinitionID: def.ID, NodeID: node.ID,
				Action: prepared.Action, RawAction: raw, ActionDigest: digest,
				Entry: prepared.Entry, TimeoutSeconds: def.TimeoutSeconds,
				ReadOnly:   prepared.Entry.Reversibility == instrument.Read,
				Discipline: def.Discipline, Emit: def.Emit,
			}
			builtList = append(builtList, built{inst: inst, rt: rt})
		}
		if buildFailed != "" {
			p.writeErrorDefLocked(def, buildFailed, workerID)
			changed = true
			continue
		}
		for _, b := range builtList {
			if err := writeJSON(p.sp.RunInstance(p.runID, def.ID, b.inst.InstanceID), b.inst); err != nil {
				p.writeErrorDefLocked(def, "write instance: "+err.Error(), workerID)
				buildFailed = err.Error()
				break
			}
		}
		if buildFailed != "" {
			changed = true
			continue
		}
		prov := Provenance{RunID: p.runID, TaskID: def.ID, Source: "swarm-expand", Worker: workerID, At: now}
		for _, b := range builtList {
			p.addRuntime(&b.rt)
			taskNode := "task:" + p.runID + ":" + b.inst.InstanceID
			_ = p.inv.UpsertNode(GraphNode{
				ID: taskNode, Type: "task", Label: b.inst.InstanceID,
				Attributes: map[string]any{
					"task_id": b.inst.InstanceID, "definition_id": def.ID, "node_id": b.inst.NodeID,
					"action_id": b.inst.ActionID, "action_digest": b.inst.ActionDigest,
					"kind": b.inst.Kind, "instrument": b.inst.Instrument,
					"discipline": b.inst.Discipline, "reversibility": b.inst.Reversibility,
					"target_host": b.inst.Host, "target_port": b.inst.Port, "target_scheme": b.inst.Scheme,
				},
				Provenance: prov, CreatedAt: now,
			}, now)
			if p.inv.HasNode(b.inst.NodeID) {
				_ = p.inv.UpsertEdge(GraphEdge{
					From: taskNode, Rel: "selected_from", To: b.inst.NodeID,
					Provenance: prov, CreatedAt: now,
				}, now)
			}
			tplNode := "tasktemplate:" + p.runID + ":" + def.ID
			if p.inv.HasNode(tplNode) {
				_ = p.inv.UpsertEdge(GraphEdge{
					From: taskNode, Rel: "expanded_from", To: tplNode,
					Provenance: prov, CreatedAt: now,
				}, now)
			}
			_ = AppendEvent(p.sp, p.runID, Event{
				Type: "task.expanded_instance", TaskID: b.inst.InstanceID,
				Actor: workerID, Detail: def.ID + " <- " + b.inst.NodeID, At: now,
			})
		}
		res := TaskResult{
			Version: ResultVersion, TaskID: def.ID, Status: "expanded",
			Reason: fmt.Sprintf("expanded %d instances from inventory op %d", len(builtList), func() int { n, _ := p.inv.StateInfo(); return n }()),
			Worker: "coordinator", Discipline: def.Discipline,
			StartedAt: now, FinishedAt: now,
		}
		if err := writeJSON(p.sp.RunResult(p.runID, def.ID), res); err == nil {
			p.results[def.ID] = res
			_ = AppendEvent(p.sp, p.runID, Event{Type: "task.expanded", TaskID: def.ID, Actor: workerID, Detail: res.Reason, At: now})
			// Project the definition expansion event into the graph.
			defRT := runtimeTask{ID: def.ID, Discipline: def.Discipline}
			_ = IngestTaskResult(p.inv, p.runID, defRT, res, now)
		} else {
			p.writeErrorDefLocked(def, "write expansion result: "+err.Error(), workerID)
		}
		changed = true
	}
	return changed, nil
}

func (p *poolState) writeBlockedDefLocked(def ValidatedTask, reason, workerID string) {
	now := p.nowFn().UTC()
	res := TaskResult{
		Version: ResultVersion, TaskID: def.ID, Status: "blocked",
		Reason: reason, Worker: "coordinator", Discipline: def.Discipline,
		StartedAt: now, FinishedAt: now,
	}
	if err := writeJSON(p.sp.RunResult(p.runID, def.ID), res); err == nil {
		p.results[def.ID] = res
		defRT := runtimeTask{ID: def.ID, Discipline: def.Discipline}
		_ = IngestTaskResult(p.inv, p.runID, defRT, res, now)
	}
	_ = AppendEvent(p.sp, p.runID, Event{Type: "task.blocked", TaskID: def.ID, Actor: workerID, Detail: reason, At: now})
}

func (p *poolState) writeErrorDefLocked(def ValidatedTask, reason, workerID string) {
	now := p.nowFn().UTC()
	res := TaskResult{
		Version: ResultVersion, TaskID: def.ID, Status: "error",
		Error: reason, Reason: reason, Worker: "coordinator", Discipline: def.Discipline,
		StartedAt: now, FinishedAt: now,
	}
	if err := writeJSON(p.sp.RunResult(p.runID, def.ID), res); err == nil {
		p.results[def.ID] = res
		defRT := runtimeTask{ID: def.ID, Discipline: def.Discipline}
		_ = IngestTaskResult(p.inv, p.runID, defRT, res, now)
	}
	_ = AppendEvent(p.sp, p.runID, Event{Type: "task.error", TaskID: def.ID, Actor: workerID, Detail: reason, At: now})
}

func (p *poolState) requirementsOKLocked(requires []GraphSelector) (bool, error) {
	for _, sel := range requires {
		nodes, err := p.inv.Select(sel)
		if err != nil {
			return false, err
		}
		if len(nodes) == 0 {
			return false, nil
		}
	}
	return true, nil
}

func (p *poolState) pickLocked() (chosen, blocked *runtimeTask, blockedReason string) {
	for _, t := range p.runtimeTasks {
		if _, done := p.results[t.ID]; done {
			continue
		}
		if p.attempted[t.ID] || p.active[t.ID] {
			continue
		}
		depsReady := true
		failed := ""
		for _, dep := range t.DependsOn {
			dr, ok := p.results[dep]
			if !ok {
				depsReady = false
				break
			}
			if dr.Status != "ok" {
				failed = fmt.Sprintf("dependency %s ended with %s", dep, dr.Status)
				break
			}
		}
		if !depsReady {
			continue
		}
		if failed != "" {
			return nil, t, failed
		}
		ok, err := p.requirementsOKLocked(t.Requires)
		if err != nil {
			return nil, t, "graph requirement: " + err.Error()
		}
		if !ok {
			continue
		}
		return t, nil, ""
	}
	return nil, nil, ""
}

func (p *poolState) markStuckLocked(workerID string) bool {
	changed := false
	now := p.nowFn().UTC()
	for _, t := range p.runtimeTasks {
		if _, done := p.results[t.ID]; done {
			continue
		}
		if p.attempted[t.ID] || p.active[t.ID] {
			continue
		}
		reason := "graph requirements or dependencies not satisfied"
		if len(t.DependsOn) > 0 {
			missing := false
			for _, dep := range t.DependsOn {
				if _, ok := p.results[dep]; !ok {
					missing = true
					break
				}
			}
			if missing {
				reason = "dependency task has no result"
			}
		}
		p.attempted[t.ID] = true
		res := TaskResult{
			Version: ResultVersion, TaskID: t.ID, ActionID: t.Action.ID,
			ActionDigest: t.ActionDigest, Status: "blocked", Reason: reason,
			Worker: "coordinator", Discipline: t.Discipline,
			StartedAt: now, FinishedAt: now,
		}
		if err := writeJSON(p.sp.RunResult(p.runID, t.ID), res); err == nil {
			p.results[t.ID] = res
			_ = IngestTaskResult(p.inv, p.runID, *t, res, now)
		}
		_ = AppendEvent(p.sp, p.runID, Event{Type: "task.blocked", TaskID: t.ID, Actor: workerID, Detail: reason, At: now})
		changed = true
	}
	for _, def := range p.defs {
		if _, done := p.results[def.ID]; done {
			continue
		}
		p.writeBlockedDefLocked(def, "graph requirements or dependencies not satisfied", workerID)
		changed = true
	}
	return changed
}

func (p *poolState) finishTask(task *runtimeTask, res TaskResult, _ string) error {
	if err := writeJSON(p.sp.RunResult(p.runID, task.ID), res); err != nil {
		res.Status = "error"
		res.Error = "write result: " + err.Error()
		_ = writeJSON(p.sp.RunResult(p.runID, task.ID), res)
	}
	_ = AppendEvent(p.sp, p.runID, Event{
		Type: "task.finished", TaskID: task.ID, AttemptID: res.AttemptID,
		Actor: "worker", Detail: res.Status, At: p.nowFn(),
	})
	p.mu.Lock()
	p.results[task.ID] = res
	delete(p.active, task.ID)
	p.activeCount--
	p.mu.Unlock()
	return nil
}

func denyRun(sp StatePaths, runID string, now time.Time, cause error) (RunSummary, error) {
	_, _ = UpdateRun(sp, runID, func(r *Run) error {
		r.Status = StatusDenied
		r.Result = ResultDenied
		r.FinishedAt = now.UTC()
		return nil
	})
	_ = AppendEvent(sp, runID, Event{Type: "run.denied", Actor: "supervisor", Detail: cause.Error(), At: now})
	return RunSummary{}, cause
}

func executeTask(ctx context.Context, sp StatePaths, runID string, authBytes, trustedKey []byte, task runtimeTask, workerID string, nowFn func() time.Time) TaskResult {
	started := nowFn().UTC()
	attemptID, _ := newID("att")
	if attemptID == "" {
		attemptID = fmt.Sprintf("att-%d", time.Now().UnixNano())
	}
	attempt := Attempt{
		Version: AttemptVersion, AttemptID: attemptID, TaskID: task.ID,
		ActionID: task.Action.ID, ActionDigest: task.ActionDigest,
		Worker: workerID, PID: os.Getpid(), StartedAt: started,
	}
	_ = writeJSON(filepath.Join(sp.RunTaskAttempts(runID, task.ID), attemptID+".json"), attempt)
	_ = AppendEvent(sp, runID, Event{Type: "task.started", TaskID: task.ID, AttemptID: attemptID, Actor: workerID, At: started})

	res := TaskResult{
		Version: ResultVersion, TaskID: task.ID, ActionID: task.Action.ID,
		ActionDigest: task.ActionDigest, AttemptID: attemptID, Worker: workerID,
		Discipline: task.Discipline, StartedAt: started,
	}
	if task.DefinitionID != "" {
		res.Reason = ""
	}
	if ctx.Err() != nil || fileExists(sp.RunCancelMarker(runID)) {
		res.Status = "cancelled"
		res.Reason = "cancelled before execution"
		res.FinishedAt = nowFn().UTC()
		return res
	}
	var writeUnlock func()
	if !task.ReadOnly {
		acquired := false
		for !acquired {
			if ctx.Err() != nil || fileExists(sp.RunCancelMarker(runID)) {
				res.Status = "cancelled"
				res.Reason = "cancelled before execution"
				res.FinishedAt = nowFn().UTC()
				return res
			}
			unlock, ok, err := tryLockFile(sp.RunWriteLock(runID))
			if err != nil {
				res.Status = "error"
				res.Error = err.Error()
				res.FinishedAt = nowFn().UTC()
				return res
			}
			if ok {
				writeUnlock = unlock
				acquired = true
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		defer writeUnlock()
	}
	run, err := LoadRun(sp.Root, runID)
	if err != nil {
		res.Status = "error"
		res.Error = err.Error()
		res.FinishedAt = nowFn().UTC()
		return res
	}
	timeout := time.Duration(task.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = time.Duration(run.TimeoutSeconds) * time.Second
	}
	execRes, execErr := app.Exec(app.Paths{
		LedgerDir: run.LedgerDir, EvidenceDir: run.EvidenceDir, Instruments: run.InstrumentsDir,
	}, task.RawAction, app.ExecOptions{
		AllowUnsandboxed: run.AllowUnsandboxed, Timeout: timeout, Sandbox: run.Sandbox,
		Authorization: authBytes, AuthStore: sp.AuthStore(),
		TrustedKey: trustedKey,
		RunID:      runID, TaskID: task.ID, AttemptID: attemptID, Now: nowFn(),
	})
	res.FinishedAt = nowFn().UTC()
	res.Verdict = string(execRes.Decision.Verdict)
	res.Checker = execRes.Decision.Checker
	res.Reason = execRes.Decision.Reason
	res.AuthorizationID = execRes.AuthorizationID
	res.Ledger = execRes.Ledger
	if execErr != nil {
		if execRes.Decision.Verdict == "deny" {
			res.Status = "denied"
		} else {
			res.Status = "error"
			res.Error = execErr.Error()
		}
		return res
	}
	res.ExitCode = execRes.ExitCode
	res.TimedOut = execRes.TimedOut
	res.Sandbox = execRes.Sandbox
	res.StdoutDigest = execRes.StdoutDigest
	res.StderrDigest = execRes.StderrDigest
	res.StdinDigest = execRes.StdinDigest
	if !execRes.Decision.Allowed() {
		res.Status = "denied"
	} else if execRes.TimedOut || execRes.ExitCode != 0 {
		res.Status = "failed"
	} else {
		res.Status = "ok"
	}
	return res
}

func watchControl(ctx context.Context, sp StatePaths, runID string, nowFn func() time.Time, workers int, stop <-chan struct{}) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	lastPause := false
	lastCancel := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-stop:
			return
		case <-ticker.C:
			pause := fileExists(sp.RunPauseMarker(runID))
			cancel := fileExists(sp.RunCancelMarker(runID))
			if cancel && !lastCancel {
				lastCancel = true
				_, _ = UpdateRun(sp, runID, func(r *Run) error {
					if r.Status != StatusCancelled && r.Status != StatusFinished {
						r.Status = StatusCancelling
					}
					return nil
				})
				_ = AppendEvent(sp, runID, Event{Type: "control.cancel", Actor: "operator", At: nowFn()})
			}
			if pause && !lastPause {
				lastPause = true
				_, _ = UpdateRun(sp, runID, func(r *Run) error {
					if r.Status == StatusRunning || r.Status == StatusQueued || r.Status == StatusResuming {
						r.Status = StatusPausing
					}
					return nil
				})
				_ = AppendEvent(sp, runID, Event{Type: "control.pause", Actor: "operator", At: nowFn()})
			}
			if !pause && lastPause {
				lastPause = false
				_, _ = UpdateRun(sp, runID, func(r *Run) error {
					if r.Status == StatusPausing || r.Status == StatusPaused || r.Status == StatusResuming {
						r.Status = StatusRunning
					}
					return nil
				})
				_ = AppendEvent(sp, runID, Event{Type: "control.resume", Actor: "operator", At: nowFn()})
			}
		}
	}
}

// Pause requests a pause barrier: no new tasks are dispatched.
func Pause(stateDir, runID string, now time.Time) (Run, error) {
	sp := StatePaths{Root: stateDir}
	run, err := LoadRun(stateDir, runID)
	if err != nil {
		return Run{}, err
	}
	switch run.Status {
	case StatusFinished, StatusCancelled, StatusDenied:
		return run, fmt.Errorf("swarm pause: run %s is already terminal (%s)", runID, run.Status)
	case StatusPaused, StatusPausing:
		return run, nil
	}
	if err := atomicWrite(sp.RunPauseMarker(runID), []byte("pause\n"), 0o600); err != nil {
		return Run{}, err
	}
	run, err = UpdateRun(sp, runID, func(r *Run) error { r.Status = StatusPausing; return nil })
	if err != nil {
		return Run{}, err
	}
	_ = AppendEvent(sp, runID, Event{Type: "control.pause", Actor: "operator", At: now})
	return run, nil
}

// Resume clears a pause barrier.
func Resume(stateDir, runID string, now time.Time) (Run, error) {
	sp := StatePaths{Root: stateDir}
	run, err := LoadRun(stateDir, runID)
	if err != nil {
		return Run{}, err
	}
	switch run.Status {
	case StatusPaused, StatusPausing, StatusResuming:
	default:
		return run, fmt.Errorf("swarm resume: run %s is not paused (status %s)", runID, run.Status)
	}
	if err := os.Remove(sp.RunPauseMarker(runID)); err != nil && !os.IsNotExist(err) {
		return Run{}, fmt.Errorf("swarm resume: %w", err)
	}
	run, err = UpdateRun(sp, runID, func(r *Run) error { r.Status = StatusRunning; return nil })
	if err != nil {
		return Run{}, err
	}
	_ = AppendEvent(sp, runID, Event{Type: "control.resume", Actor: "operator", At: now})
	return run, nil
}

// Cancel makes cancellation monotonic. In-flight tasks finish and are recorded;
// no task that has not started is admitted after the marker is observed.
func Cancel(stateDir, runID string, now time.Time) (Run, error) {
	sp := StatePaths{Root: stateDir}
	run, err := LoadRun(stateDir, runID)
	if err != nil {
		return Run{}, err
	}
	if run.Status == StatusFinished || run.Status == StatusCancelled || run.Status == StatusDenied {
		return run, nil
	}
	if err := atomicWrite(sp.RunCancelMarker(runID), []byte("cancel\n"), 0o600); err != nil {
		return Run{}, err
	}
	detail := "cancel requested"
	run, err = UpdateRun(sp, runID, func(r *Run) error {
		switch r.Status {
		case StatusFinished, StatusCancelled, StatusDenied:
			return nil
		case StatusQueued:
			r.Status = StatusCancelled
			r.Result = ResultNone
			r.FinishedAt = now.UTC()
			detail = "cancelled queued run"
		default:
			r.Status = StatusCancelling
		}
		return nil
	})
	if err != nil {
		return Run{}, err
	}
	_ = AppendEvent(sp, runID, Event{Type: "control.cancel", Actor: "operator", Detail: detail, At: now})
	return run, nil
}

func loadRunResults(sp StatePaths, runID string) (map[string]TaskResult, error) {
	out := map[string]TaskResult{}
	entries, err := os.ReadDir(sp.RunResultsDir(runID))
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, fmt.Errorf("swarm run: results: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		res, err := readTaskResult(filepath.Join(sp.RunResultsDir(runID), entry.Name()))
		if err != nil {
			return nil, err
		}
		out[res.TaskID] = res
	}
	return out, nil
}

func loadAttemptedAll(sp StatePaths, runID string) (map[string]bool, error) {
	out := map[string]bool{}
	entries, err := os.ReadDir(sp.RunAttemptsDir(runID))
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, fmt.Errorf("swarm run: attempts: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(sp.RunAttemptsDir(runID), entry.Name()))
		if err != nil {
			continue
		}
		for _, f := range files {
			if !f.IsDir() && strings.HasSuffix(f.Name(), ".json") {
				out[entry.Name()] = true
				break
			}
		}
	}
	return out, nil
}

// BuildSummary reads the current run and computes operator-visible task states.
func BuildSummary(stateDir, runID string) (RunSummary, error) {
	stateAbs, err := filepath.Abs(stateDir)
	if err != nil {
		return RunSummary{}, fmt.Errorf("swarm summary: %w", err)
	}
	sp := StatePaths{Root: stateAbs}
	run, err := LoadRun(stateAbs, runID)
	if err != nil {
		return RunSummary{}, err
	}
	planBytes, err := os.ReadFile(sp.RunPlan(runID))
	if err != nil {
		return RunSummary{}, fmt.Errorf("swarm summary: plan: %w", err)
	}
	paths := app.Paths{LedgerDir: run.LedgerDir, EvidenceDir: run.EvidenceDir, Instruments: run.InstrumentsDir}
	vp, err := ValidatePlan(planBytes, paths)
	if err != nil {
		return RunSummary{}, err
	}
	results, err := loadRunResults(sp, runID)
	if err != nil {
		return RunSummary{}, err
	}
	attempted, err := loadAttemptedAll(sp, runID)
	if err != nil {
		return RunSummary{}, err
	}
	instances, err := sortedInstanceRecords(sp, runID)
	if err != nil {
		return RunSummary{}, err
	}
	instancesByDef := map[string][]Instance{}
	for _, inst := range instances {
		instancesByDef[inst.DefinitionID] = append(instancesByDef[inst.DefinitionID], inst)
	}
	summary := RunSummary{
		RunID: run.RunID, PreviewID: run.PreviewID, SessionID: run.SessionID,
		PlanID: run.PlanID, Engagement: run.Engagement, Status: run.Status,
		Result: run.Result, CreatedAt: run.CreatedAt, StartedAt: run.StartedAt,
		FinishedAt: run.FinishedAt, Workers: run.Workers, LedgerDir: run.LedgerDir,
		EvidenceDir: run.EvidenceDir, InventoryDir: run.InventoryDir, Continuation: "none",
	}
	addView := func(view TaskView) {
		summary.Tasks = append(summary.Tasks, view)
		summary.Counts.Total++
		switch view.State {
		case "ok":
			summary.Counts.Ok++
		case "expanded":
			summary.Counts.Expanded++
		case "failed":
			summary.Counts.Failed++
		case "denied":
			summary.Counts.Denied++
		case "blocked":
			summary.Counts.Blocked++
		case "error":
			summary.Counts.Error++
		case "cancelled":
			summary.Counts.Cancelled++
		case "running":
			summary.Counts.Running++
		case "pending":
			summary.Counts.Pending++
		case "indeterminate":
			summary.Counts.Indeterminate++
		}
	}
	applyResult := func(view *TaskView, taskID string) {
		if res, ok := results[taskID]; ok {
			view.State = res.Status
			view.Verdict = res.Verdict
			view.Checker = res.Checker
			view.Reason = res.Reason
			view.ExitCode = res.ExitCode
			view.TimedOut = res.TimedOut
			view.AttemptID = res.AttemptID
			view.StdoutDigest = res.StdoutDigest
			view.StderrDigest = res.StderrDigest
			view.StdinDigest = res.StdinDigest
			view.Ledger = res.Ledger
			view.Worker = res.Worker
			view.AuthorizationID = res.AuthorizationID
			view.Error = res.Error
		} else if attempted[taskID] {
			switch run.Status {
			case StatusQueued, StatusRunning, StatusPausing, StatusPaused, StatusResuming, StatusCancelling, StatusReconciling:
				view.State = "running"
			default:
				view.State = "indeterminate"
			}
		} else {
			view.State = "pending"
		}
	}
	for _, task := range vp.Tasks {
		if task.ForEach != nil {
			defView := TaskView{
				TaskID: task.ID, Kind: string(task.ForEach.Action.Kind),
				Instrument: task.TemplateEntry.Name, Reversibility: string(task.TemplateEntry.Reversibility),
				Discipline: task.Discipline,
			}
			applyResult(&defView, task.ID)
			addView(defView)
			for _, inst := range instancesByDef[task.ID] {
				view := TaskView{
					TaskID: inst.InstanceID, DefinitionID: inst.DefinitionID, NodeID: inst.NodeID,
					ActionID: inst.ActionID, Kind: inst.Kind, Instrument: inst.Instrument,
					Host: inst.Host, Port: inst.Port, Reversibility: inst.Reversibility,
					Discipline: inst.Discipline,
				}
				applyResult(&view, inst.InstanceID)
				addView(view)
			}
			continue
		}
		view := TaskView{
			TaskID: task.ID, ActionID: task.Action.ID, Kind: string(task.Action.Kind),
			Instrument: task.Entry.Name, Host: task.Action.Target.Name(), Port: task.Action.Target.Port,
			Reversibility: string(task.Entry.Reversibility), Discipline: task.Discipline,
		}
		applyResult(&view, task.ID)
		if view.State == "pending" {
			for _, dep := range task.DependsOn {
				if dr, ok := results[dep]; ok && dr.Status != "ok" {
					view.State = "blocked"
					view.Reason = fmt.Sprintf("dependency %s ended with %s", dep, dr.Status)
					break
				}
			}
		}
		addView(view)
	}
	if summary.Result == "" || summary.Result == ResultNone {
		summary.Result = classifyResult(summary.Counts, summary.Status)
	}
	return summary, nil
}

func classifyResult(c TaskCounts, status string) string {
	if status == StatusDenied {
		return ResultDenied
	}
	if c.Indeterminate > 0 || c.Running > 0 {
		return ResultIndeterminate
	}
	if c.Total > 0 && c.Ok+c.Expanded == c.Total {
		return ResultComplete
	}
	if c.Ok > 0 || c.Expanded > 0 {
		return ResultPartial
	}
	if c.Total > 0 && c.Denied == c.Total {
		return ResultDenied
	}
	if c.Total > 0 && c.Pending == 0 && (c.Failed+c.Denied+c.Blocked+c.Error+c.Cancelled) == c.Total {
		if status == StatusCancelled {
			return ResultPartial
		}
		return ResultFailed
	}
	if c.Total > 0 && (c.Pending > 0 || c.Cancelled > 0) {
		if status == StatusCancelled {
			return ResultPartial
		}
		return ResultNone
	}
	return ResultNone
}

// Events returns the run's event log, optionally filtered by task.
func Events(stateDir, runID, taskID string) ([]Event, error) {
	sp := StatePaths{Root: stateDir}
	if _, err := LoadRun(stateDir, runID); err != nil {
		return nil, err
	}
	events, err := ReadEvents(sp.RunEvents(runID))
	if err != nil {
		return nil, err
	}
	if taskID == "" {
		return events, nil
	}
	var out []Event
	for _, ev := range events {
		if ev.TaskID == taskID {
			out = append(out, ev)
		}
	}
	return out, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
