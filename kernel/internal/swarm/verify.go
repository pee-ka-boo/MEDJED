package swarm

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"medjed.dev/kernel/internal/action"
	"medjed.dev/kernel/internal/evidence"
	"medjed.dev/kernel/internal/grant"
	"medjed.dev/kernel/internal/ledger"
)

// VerifyResult is the deterministic offline verdict for one run.
type VerifyResult struct {
	RunID      string            `json:"run_id"`
	Verdict    string            `json:"verdict"`
	Assurance  map[string]string `json:"assurance"`
	Reasons    []string          `json:"reasons,omitempty"`
	Counts     TaskCounts        `json:"counts"`
	Unresolved []string          `json:"unresolved,omitempty"`
}

const (
	VerdictVerifiedComplete    = "verified-complete"
	VerdictVerifiedWithFailure = "verified-with-failures"
	VerdictIncomplete          = "incomplete"
	VerdictIndeterminate       = "indeterminate"
	VerdictInvalid             = "invalid"
)

type offlineTask struct {
	id           string
	actionID     string
	actionDigest string
	dependsOn    []string
	forEach      bool
	definitionID string
	nodeID       string
}

// Verify checks the run's package integrity, authorization binding, event
// chain, ledger, evidence, and task coverage without running workers.
func Verify(stateDir, runID string) (VerifyResult, error) {
	return VerifyWithPublicKey(stateDir, runID, nil)
}

// VerifyWithPublicKey verifies a run and, when pub is provided, the Ed25519
// signature on its authorization grant.
func VerifyWithPublicKey(stateDir, runID string, pub ed25519.PublicKey) (VerifyResult, error) {
	stateAbs, err := filepath.Abs(stateDir)
	if err != nil {
		return VerifyResult{}, fmt.Errorf("swarm verify: %w", err)
	}
	sp := StatePaths{Root: stateAbs}
	run, err := LoadRun(stateAbs, runID)
	if err != nil {
		return VerifyResult{}, err
	}
	res := VerifyResult{
		RunID: run.RunID,
		Assurance: map[string]string{
			"package_integrity": "pass",
			"authorization":     "pass",
			"grant_signature":   "unsigned",
			"event_log":         "pass",
			"ledger":            "pass",
			"evidence":          "pass",
			"inventory":         "pass",
			"coverage":          "pass",
			"outcome":           "pass",
		},
	}
	var invalid, incomplete, indeterminate, failures []string
	failDim := func(dim, reason string) {
		res.Assurance[dim] = "fail"
		invalid = append(invalid, reason)
	}
	incDim := func(dim, reason string) {
		if res.Assurance[dim] != "fail" {
			res.Assurance[dim] = "incomplete"
		}
		incomplete = append(incomplete, reason)
	}
	indDim := func(dim, reason string) {
		if res.Assurance[dim] == "pass" {
			res.Assurance[dim] = "indeterminate"
		}
		indeterminate = append(indeterminate, reason)
	}

	planBytes, err := os.ReadFile(sp.RunPlan(runID))
	if err != nil {
		failDim("package_integrity", "plan copy unreadable: "+err.Error())
		return finishVerify(res, invalid, incomplete, indeterminate, failures), nil
	}
	authBytes, err := os.ReadFile(sp.RunAuthorization(runID))
	if err != nil {
		failDim("package_integrity", "authorization copy unreadable: "+err.Error())
		return finishVerify(res, invalid, incomplete, indeterminate, failures), nil
	}
	if sha256Hex(planBytes) != run.PlanDigest {
		failDim("package_integrity", "plan digest does not match run manifest")
	}
	if sha256Hex(authBytes) != run.AuthorizationDigest {
		failDim("package_integrity", "authorization digest does not match run manifest")
	}
	previewPath := filepath.Join(sp.RunDir(runID), "preview.json")
	if b, err := os.ReadFile(previewPath); err == nil {
		var pv Preview
		if err := decodeStrict(b, &pv, "swarm preview copy"); err != nil {
			failDim("package_integrity", "preview copy invalid: "+err.Error())
		} else if pv.PlanDigest != run.PlanDigest || pv.AuthorizationDigest != run.AuthorizationDigest || pv.GrantDigest != run.GrantDigest || pv.PreviewID != run.PreviewID {
			failDim("package_integrity", "preview copy binding mismatch")
		}
	} else {
		incDim("package_integrity", "preview copy missing")
	}

	tasks, taskErr := offlinePlan(planBytes, run.Engagement)
	if taskErr != nil {
		failDim("package_integrity", "plan invalid: "+taskErr.Error())
		return finishVerify(res, invalid, incomplete, indeterminate, failures), nil
	}

	started := run.StartedAt
	if started.IsZero() {
		started = run.CreatedAt
	}
	g, gerr := grant.DecodeAt(authBytes, started)
	if gerr != nil {
		failDim("authorization", "grant invalid: "+gerr.Error())
	} else {
		if g.Digest() != run.GrantDigest || g.ID != run.GrantID {
			failDim("authorization", "grant identity does not match run manifest")
		}
		if g.PlanDigest != run.PlanDigest {
			failDim("authorization", "grant plan_digest does not match run plan")
		}
		if g.Engagement != run.Engagement {
			failDim("authorization", "grant engagement does not match run engagement")
		}
		signed := g.Signature != ""
		if signed {
			if len(pub) == 0 {
				failDim("grant_signature", "signed grant requires a trusted public key for verification")
			} else if serr := grant.VerifySignature(g, pub); serr != nil {
				failDim("grant_signature", serr.Error())
			} else {
				res.Assurance["grant_signature"] = "pass"
			}
		} else if len(pub) > 0 {
			failDim("grant_signature", "trusted public key supplied but grant is unsigned")
		}
		if run.GrantSigned != signed {
			failDim("grant_signature", "grant signature presence does not match run manifest")
		}
		if run.GrantSigner != g.Signer {
			failDim("grant_signature", "grant signer does not match run manifest")
		}
		if run.TrustedKey != "" {
			raw, err := base64.StdEncoding.DecodeString(run.TrustedKey)
			if err != nil || len(raw) != ed25519.PublicKeySize {
				failDim("grant_signature", "trusted key in run manifest is invalid")
			} else if len(pub) > 0 && !bytes.Equal(raw, []byte(pub)) {
				failDim("grant_signature", "trusted public key does not match run manifest")
			}
		}
	}

	events, everr := ReadEvents(sp.RunEvents(runID))
	if everr != nil {
		failDim("event_log", "event log unreadable: "+everr.Error())
	} else if verr := VerifyEvents(events); verr != nil {
		failDim("event_log", "event chain invalid: "+verr.Error())
	}

	results, resultErr := loadRunResults(sp, runID)
	if resultErr != nil {
		failDim("package_integrity", "results unreadable: "+resultErr.Error())
	}
	resultsByTask := results
	instances, instErr := sortedInstanceRecords(sp, runID)
	if instErr != nil {
		failDim("package_integrity", "instances unreadable: "+instErr.Error())
	}
	for _, inst := range instances {
		def, ok := tasks[inst.DefinitionID]
		if !ok || !def.forEach {
			failDim("package_integrity", "instance for undeclared fan-out definition "+inst.DefinitionID)
			continue
		}
		if _, exists := tasks[inst.InstanceID]; exists {
			failDim("package_integrity", "duplicate task id from instance "+inst.InstanceID)
			continue
		}
		if inst.Version != InstanceVersion || inst.InstanceID == "" || inst.NodeID == "" {
			failDim("package_integrity", "instance identity invalid for "+inst.InstanceID)
		}
		act, err := action.Decode(inst.Action)
		if err != nil {
			failDim("package_integrity", "instance action invalid for "+inst.InstanceID+": "+err.Error())
			continue
		}
		if act.ID != inst.ActionID || act.Digest() != inst.ActionDigest {
			failDim("package_integrity", "instance action binding mismatch for "+inst.InstanceID)
		}
		if act.Kind != action.Kind(inst.Kind) || act.Target.Host != inst.Host || act.Target.Port != inst.Port {
			failDim("package_integrity", "instance target binding mismatch for "+inst.InstanceID)
		}
		tasks[inst.InstanceID] = offlineTask{
			id: inst.InstanceID, actionID: inst.ActionID, actionDigest: inst.ActionDigest,
			definitionID: inst.DefinitionID, nodeID: inst.NodeID,
		}
	}
	for taskID, r := range resultsByTask {
		if _, ok := tasks[taskID]; !ok {
			failDim("package_integrity", "result for undeclared task "+taskID)
		}
		if r.Version != ResultVersion {
			failDim("package_integrity", fmt.Sprintf("task %s result version %q", taskID, r.Version))
		}
	}

	attemptsByTask := map[string][]Attempt{}
	attemptsDir := sp.RunAttemptsDir(runID)
	if entries, err := os.ReadDir(attemptsDir); err == nil {
		for _, te := range entries {
			if !te.IsDir() {
				continue
			}
			taskID := te.Name()
			if _, ok := tasks[taskID]; !ok {
				failDim("package_integrity", "attempt directory for undeclared task "+taskID)
				continue
			}
			files, err := os.ReadDir(filepath.Join(attemptsDir, taskID))
			if err != nil {
				failDim("package_integrity", "attempt directory unreadable: "+taskID)
				continue
			}
			for _, f := range files {
				if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
					continue
				}
				var at Attempt
				if err := readJSON(filepath.Join(attemptsDir, taskID, f.Name()), &at, "swarm attempt"); err != nil {
					failDim("package_integrity", "attempt unreadable: "+err.Error())
					continue
				}
				if at.Version != AttemptVersion || at.TaskID != taskID || at.AttemptID+".json" != f.Name() {
					failDim("package_integrity", "attempt identity mismatch for task "+taskID)
				}
				if want, ok := tasks[taskID]; ok && (at.ActionID != want.actionID || at.ActionDigest != want.actionDigest) {
					failDim("package_integrity", "attempt action binding mismatch for task "+taskID)
				}
				attemptsByTask[taskID] = append(attemptsByTask[taskID], at)
			}
		}
	} else if !os.IsNotExist(err) {
		failDim("package_integrity", "attempts directory unreadable: "+err.Error())
	}

	// Verify the ledger chain when any execution was attempted.
	ledgerRecords, ledgerErr := verifyRunLedger(sp, run)
	if ledgerErr != nil {
		failDim("ledger", ledgerErr.Error())
	}

	// Check authorization consumption records.
	consumptions, cerr := loadConsumptions(sp, run.GrantID)
	if cerr != nil {
		failDim("authorization", "consumption ledger: "+cerr.Error())
	}
	consumeByAction := map[string]grant.Consumption{}
	for _, c := range consumptions {
		if c.GrantDigest != run.GrantDigest || c.PlanDigest != run.PlanDigest || c.Engagement != run.Engagement {
			failDim("authorization", "consumption record binding mismatch")
		}
		if gerr == nil {
			if c.ConsumedAt.Before(g.IssuedAt) || !c.ConsumedAt.Before(g.ExpiresAt) {
				failDim("authorization", "consumption record outside grant validity window")
			}
		}
		if c.RunID != "" && c.RunID != run.RunID {
			continue
		}
		consumeByAction[c.ActionDigest+"\x00"+c.AttemptID] = c
	}
	if run.InventoryDir == "" {
		failDim("inventory", "run has no inventory directory")
	} else if invSummary, issues, ierr := VerifyInventory(run.InventoryDir, run.Engagement); ierr != nil {
		failDim("inventory", "inventory verify: "+ierr.Error())
	} else if !invSummary.Exists {
		failDim("inventory", "inventory manifest missing")
	} else {
		for _, issue := range issues {
			failDim("inventory", issue)
		}
		if inv, err := OpenInventory(run.InventoryDir, run.Engagement, false, time.Now().UTC()); err == nil {
			for taskID, r := range resultsByTask {
				if r.Status == "expanded" {
					continue
				}
				obs := "observation:" + run.RunID + ":" + taskID
				if _, ok := inv.Nodes[obs]; !ok {
					failDim("inventory", "result not projected into shared inventory: "+taskID)
				}
			}
		}
	}

	for _, task := range sortedTasks(tasks) {
		res.Counts.Total++
		tr, hasResult := resultsByTask[task.id]
		attempts := attemptsByTask[task.id]
		if task.forEach {
			if !hasResult {
				res.Counts.Pending++
				incDim("coverage", "fan-out definition "+task.id+" has no expansion result")
				res.Unresolved = append(res.Unresolved, task.id)
				continue
			}
			if tr.TaskID != task.id {
				failDim("package_integrity", "fan-out definition result id mismatch for "+task.id)
			}
			switch tr.Status {
			case "expanded":
				res.Counts.Expanded++
			case "blocked":
				res.Counts.Blocked++
				failures = append(failures, fmt.Sprintf("fan-out %s blocked", task.id))
			case "error":
				res.Counts.Error++
				failures = append(failures, fmt.Sprintf("fan-out %s error", task.id))
			default:
				failDim("package_integrity", fmt.Sprintf("fan-out %s has unknown result status %q", task.id, tr.Status))
			}
			continue
		}
		if hasResult {
			if tr.TaskID != task.id || tr.ActionID != task.actionID || tr.ActionDigest != task.actionDigest {
				failDim("package_integrity", "result binding mismatch for task "+task.id)
			}
			switch tr.Status {
			case "ok":
				res.Counts.Ok++
			case "failed":
				res.Counts.Failed++
				failures = append(failures, fmt.Sprintf("task %s failed", task.id))
			case "denied":
				res.Counts.Denied++
				failures = append(failures, fmt.Sprintf("task %s denied", task.id))
			case "blocked":
				res.Counts.Blocked++
				failures = append(failures, fmt.Sprintf("task %s blocked", task.id))
			case "error":
				res.Counts.Error++
				failures = append(failures, fmt.Sprintf("task %s error", task.id))
			case "cancelled":
				res.Counts.Cancelled++
				failures = append(failures, fmt.Sprintf("task %s cancelled", task.id))
			default:
				failDim("package_integrity", fmt.Sprintf("task %s has unknown result status %q", task.id, tr.Status))
			}
			if tr.Status != "blocked" && tr.AttemptID == "" {
				failDim("package_integrity", "task "+task.id+" result has no attempt id")
			}
			if tr.AttemptID != "" {
				found := false
				for _, at := range attempts {
					if at.AttemptID == tr.AttemptID {
						found = true
						break
					}
				}
				if !found {
					failDim("package_integrity", "task "+task.id+" result names a missing attempt")
				}
			}
			if tr.Status == "ok" || tr.Status == "failed" {
				if tr.AuthorizationID == "" {
					failDim("authorization", "task "+task.id+" executed without authorization id")
				}
				if _, ok := consumeByAction[tr.ActionDigest+"\x00"+tr.AttemptID]; !ok {
					failDim("authorization", "task "+task.id+" has no matching consumption record")
				}
				if !hasLedgerRecord(ledgerRecords, task.id, tr.ActionDigest) {
					failDim("ledger", "task "+task.id+" has no matching ledger record")
				}
			}
			if !verifyResultEvidence(sp, run, tr, &res, failDim, incDim) {
				// dimension already recorded
			}
		} else if len(attempts) > 0 {
			res.Counts.Indeterminate++
			indDim("coverage", "task "+task.id+" has an attempt without a terminal result")
			res.Unresolved = append(res.Unresolved, task.id)
		} else {
			depsResolved := true
			depFailed := false
			for _, dep := range task.dependsOn {
				if dr, ok := resultsByTask[dep]; ok {
					if dr.Status != "ok" {
						depFailed = true
					}
				} else {
					depsResolved = false
				}
			}
			if depFailed {
				res.Counts.Blocked++
				failures = append(failures, fmt.Sprintf("task %s blocked by failed dependency", task.id))
			} else {
				res.Counts.Pending++
				incDim("coverage", "task "+task.id+" has no attempt or result")
				res.Unresolved = append(res.Unresolved, task.id)
			}
			_ = depsResolved
		}
	}
	return finishVerify(res, invalid, incomplete, indeterminate, failures), nil
}

func finishVerify(res VerifyResult, invalid, incomplete, indeterminate, failures []string) VerifyResult {
	switch {
	case len(invalid) > 0:
		res.Verdict = VerdictInvalid
		res.Reasons = append(res.Reasons, invalid...)
		if res.Assurance["outcome"] == "pass" {
			res.Assurance["outcome"] = "fail"
		}
	case len(incomplete) > 0:
		res.Verdict = VerdictIncomplete
		res.Reasons = append(res.Reasons, incomplete...)
	case len(indeterminate) > 0:
		res.Verdict = VerdictIndeterminate
		res.Reasons = append(res.Reasons, indeterminate...)
	case len(failures) > 0:
		res.Verdict = VerdictVerifiedWithFailure
		res.Reasons = append(res.Reasons, failures...)
		res.Assurance["outcome"] = "fail"
	default:
		res.Verdict = VerdictVerifiedComplete
		res.Assurance["outcome"] = "pass"
	}
	return res
}

func offlinePlan(planBytes []byte, engagement string) (map[string]offlineTask, error) {
	plan, err := DecodePlan(planBytes)
	if err != nil {
		return nil, err
	}
	if plan.Version != PlanVersion || !safeIDPattern.MatchString(plan.PlanID) || !engagementPattern.MatchString(plan.Engagement) {
		return nil, fmt.Errorf("plan identity invalid")
	}
	if plan.Engagement != engagement {
		return nil, fmt.Errorf("plan engagement does not match run")
	}
	if len(plan.Tasks) == 0 {
		return nil, fmt.Errorf("plan has no tasks")
	}
	out := map[string]offlineTask{}
	seenActions := map[string]bool{}
	foreachDefs := map[string]bool{}
	order := map[string]int{}
	for i, task := range plan.Tasks {
		if !safeIDPattern.MatchString(task.ID) || task.ID == "" {
			return nil, fmt.Errorf("task %d id invalid", i)
		}
		if _, exists := out[task.ID]; exists {
			return nil, fmt.Errorf("duplicate task id %s", task.ID)
		}
		for j, dep := range task.DependsOn {
			di, ok := order[dep]
			if !ok || di >= i {
				return nil, fmt.Errorf("task %s dependency %s is not an earlier task", task.ID, dep)
			}
			if foreachDefs[dep] {
				return nil, fmt.Errorf("task %s depends on fan-out definition %s", task.ID, dep)
			}
			for _, prev := range task.DependsOn[:j] {
				if prev == dep {
					return nil, fmt.Errorf("task %s duplicate dependency %s", task.ID, dep)
				}
			}
		}
		hasAction := len(bytes.TrimSpace(task.Action)) > 0 && string(bytes.TrimSpace(task.Action)) != "null"
		if task.ForEach != nil {
			if hasAction {
				return nil, fmt.Errorf("task %s sets both action and for_each", task.ID)
			}
			f := task.ForEach
			if (strings.TrimSpace(f.Select.NodeType) == "" && len(f.Select.Where) == 0) || f.Max < 1 || f.Max > 1024 {
				return nil, fmt.Errorf("task %s fan-out selector invalid", task.ID)
			}
			if strings.TrimSpace(f.Action.Instrument) == "" || !f.Action.Kind.Valid() || strings.TrimSpace(f.Action.RequestedBy) == "" {
				return nil, fmt.Errorf("task %s fan-out template invalid", task.ID)
			}
			order[task.ID] = i
			foreachDefs[task.ID] = true
			out[task.ID] = offlineTask{id: task.ID, dependsOn: append([]string(nil), task.DependsOn...), forEach: true}
			continue
		}
		act, err := action.Decode(task.Action)
		if err != nil {
			return nil, fmt.Errorf("task %s action: %w", task.ID, err)
		}
		if act.Engagement != plan.Engagement {
			return nil, fmt.Errorf("task %s action engagement mismatch", task.ID)
		}
		if seenActions[act.ID] {
			return nil, fmt.Errorf("duplicate action id %s", act.ID)
		}
		seenActions[act.ID] = true
		order[task.ID] = i
		out[task.ID] = offlineTask{id: task.ID, actionID: act.ID, actionDigest: act.Digest(), dependsOn: append([]string(nil), task.DependsOn...)}
	}
	return out, nil
}

func sortedTasks(tasks map[string]offlineTask) []offlineTask {
	// Plan order is preserved by the numeric suffix-free deterministic sort:
	// tasks were inserted in plan order, so recover it from repeated scans.
	// A map has no order; sort by dependency-less lexical id for stable output.
	ids := make([]string, 0, len(tasks))
	for id := range tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]offlineTask, 0, len(ids))
	for _, id := range ids {
		out = append(out, tasks[id])
	}
	return out
}

func verifyRunLedger(sp StatePaths, run Run) ([]ledger.Record, error) {
	path := filepath.Join(run.LedgerDir, run.Engagement+".jsonl")
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("ledger unreadable: %w", err)
	}
	if _, err := ledger.VerifyFile(path); err != nil {
		return nil, fmt.Errorf("ledger verify failed: %w", err)
	}
	return ledger.Read(path)
}

func hasLedgerRecord(recs []ledger.Record, taskID, actionDigest string) bool {
	for _, r := range recs {
		if r.Phase == ledger.PhaseDecision && r.TaskID == taskID && r.ActionDigest == actionDigest {
			return true
		}
	}
	return false
}

func loadConsumptions(sp StatePaths, grantID string) ([]grant.Consumption, error) {
	dir := filepath.Join(sp.AuthStore(), "grants", grantID, "records")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []grant.Consumption
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var c grant.Consumption
		if err := decodeStrict(b, &c, "grant consumption"); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func verifyResultEvidence(sp StatePaths, run Run, tr TaskResult, res *VerifyResult, failDim func(string, string), incDim func(string, string)) bool {
	digests := []string{tr.StdoutDigest, tr.StderrDigest, tr.StdinDigest}
	needStore := false
	for _, d := range digests {
		if d != "" {
			needStore = true
		}
	}
	if !needStore {
		return true
	}
	store, err := evidence.Open(run.EvidenceDir)
	if err != nil {
		failDim("evidence", "evidence store unreadable: "+err.Error())
		return false
	}
	for _, d := range digests {
		if d == "" {
			continue
		}
		if !validDigest(d) {
			failDim("evidence", "task "+tr.TaskID+" has invalid evidence digest")
			continue
		}
		if _, err := store.Get(d); err != nil {
			if _, statErr := os.Stat(filepath.Join(run.EvidenceDir, d[:2], d)); os.IsNotExist(statErr) {
				incDim("evidence", "task "+tr.TaskID+" evidence blob missing")
			} else {
				failDim("evidence", "task "+tr.TaskID+" evidence invalid: "+err.Error())
			}
		}
	}
	return true
}

// LatestVerify looks up the latest run and verifies it.
func LatestVerify(stateDir string) (VerifyResult, error) {
	run, err := LatestRun(stateDir)
	if err != nil {
		return VerifyResult{}, err
	}
	return Verify(stateDir, run.RunID)
}
