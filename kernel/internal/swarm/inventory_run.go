package swarm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"medjed.dev/kernel/internal/action"
	"medjed.dev/kernel/internal/instrument"
)

type runtimeTask struct {
	ID             string
	DefinitionID   string
	NodeID         string
	Action         action.Action
	RawAction      []byte
	ActionDigest   string
	Entry          instrument.Entry
	DependsOn      []string
	TimeoutSeconds int
	ReadOnly       bool
	Discipline     string
	Requires       []GraphSelector
	Emit           *EmitSpec
}

func normalizeGraphHost(host string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(host)), ".")
}

func targetNodeIDs(t action.Target) (hostID, ipID, portID string) {
	h := normalizeGraphHost(t.Host)
	ip := strings.TrimSpace(t.IP)
	if h != "" {
		hostID = "host:" + h
	}
	if ip != "" {
		if parsed := net.ParseIP(ip); parsed != nil {
			ip = parsed.String()
		}
		ipID = "ip:" + strings.ToLower(ip)
	}
	ident := h
	if ident == "" {
		ident = strings.ToLower(ip)
	}
	if t.Port > 0 && ident != "" {
		portID = fmt.Sprintf("port:%s:%d", ident, t.Port)
		if t.Scheme != "" {
			portID += "/" + strings.ToLower(t.Scheme)
		}
	}
	return hostID, ipID, portID
}

func seedTargetNodes(inv *Inventory, runID, taskID string, t action.Target, prov Provenance, now time.Time) (hostID, ipID, portID string, err error) {
	hostID, ipID, portID = targetNodeIDs(t)
	base := map[string]any{"source": "swarm"}
	if t.Host != "" {
		hostID = "host:" + normalizeGraphHost(t.Host)
		if err := inv.UpsertNode(GraphNode{
			ID: hostID, Type: "host", Label: normalizeGraphHost(t.Host),
			Attributes: map[string]any{"host": normalizeGraphHost(t.Host), "ip": t.IP, "source": "swarm"},
			Provenance: prov, CreatedAt: now.UTC(),
		}, now); err != nil {
			return "", "", "", err
		}
	}
	if t.IP != "" {
		ip := t.IP
		if parsed := net.ParseIP(ip); parsed != nil {
			ip = parsed.String()
		}
		ipID = "ip:" + strings.ToLower(ip)
		if err := inv.UpsertNode(GraphNode{
			ID: ipID, Type: "ip", Label: ip,
			Attributes: map[string]any{"ip": ip, "source": "swarm"},
			Provenance: prov, CreatedAt: now.UTC(),
		}, now); err != nil {
			return "", "", "", err
		}
	}
	if t.Port > 0 && portID != "" {
		attrs := map[string]any{"port": t.Port, "source": "swarm"}
		if t.Host != "" {
			attrs["host"] = normalizeGraphHost(t.Host)
		}
		if t.IP != "" {
			ip := t.IP
			if parsed := net.ParseIP(ip); parsed != nil {
				ip = parsed.String()
			}
			attrs["ip"] = ip
		}
		if t.Scheme != "" {
			attrs["scheme"] = strings.ToLower(t.Scheme)
		}
		if err := inv.UpsertNode(GraphNode{
			ID: portID, Type: "port", Label: fmt.Sprintf("%s:%d", firstNonEmpty(t.Host, t.IP), t.Port),
			Attributes: attrs, Provenance: prov, CreatedAt: now.UTC(),
		}, now); err != nil {
			return "", "", "", err
		}
		if hostID != "" {
			if err := inv.UpsertEdge(GraphEdge{
				From: hostID, Rel: "has_port", To: portID, Provenance: prov, CreatedAt: now.UTC(),
			}, now); err != nil {
				return "", "", "", err
			}
		}
		if ipID != "" {
			if err := inv.UpsertEdge(GraphEdge{
				From: ipID, Rel: "has_port", To: portID, Provenance: prov, CreatedAt: now.UTC(),
			}, now); err != nil {
				return "", "", "", err
			}
		}
	}
	_ = base
	_ = taskID
	_ = runID
	return hostID, ipID, portID, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// SeedRunInventory writes the plan, task and target projection into the shared
// inventory before workers start.
func SeedRunInventory(inv *Inventory, runID string, vp ValidatedPlan, now time.Time) error {
	prov := Provenance{RunID: runID, Source: "swarm-seed", At: now.UTC()}
	planNode := "plan:" + runID + ":" + vp.Plan.PlanID
	if err := inv.UpsertNode(GraphNode{
		ID: planNode, Type: "plan", Label: vp.Plan.PlanID,
		Attributes: map[string]any{
			"plan_id": vp.Plan.PlanID, "engagement": vp.Plan.Engagement,
			"plan_digest": vp.Digest, "task_count": len(vp.Tasks),
		},
		Provenance: prov, CreatedAt: now.UTC(),
	}, now); err != nil {
		return err
	}
	for _, task := range vp.Tasks {
		taskProv := prov
		taskProv.TaskID = task.ID
		if task.ForEach != nil {
			nodeID := "tasktemplate:" + runID + ":" + task.ID
			attrs := map[string]any{
				"task_id": task.ID, "discipline": task.Discipline,
				"instrument": task.ForEach.Action.Instrument, "kind": string(task.ForEach.Action.Kind),
				"max_instances": task.ForEach.Max, "select_node_type": task.ForEach.Select.NodeType,
			}
			if len(task.ForEach.Select.Where) > 0 {
				if b, err := json.Marshal(task.ForEach.Select.Where); err == nil {
					attrs["select_where"] = string(b)
				}
			}
			if err := inv.UpsertNode(GraphNode{
				ID: nodeID, Type: "task_template", Label: task.ID,
				Attributes: attrs, Provenance: taskProv, CreatedAt: now.UTC(),
			}, now); err != nil {
				return err
			}
			if err := inv.UpsertEdge(GraphEdge{From: planNode, Rel: "contains", To: nodeID, Provenance: taskProv, CreatedAt: now.UTC()}, now); err != nil {
				return err
			}
			continue
		}
		taskNode := "task:" + runID + ":" + task.ID
		attrs := map[string]any{
			"task_id": task.ID, "action_id": task.Action.ID, "kind": string(task.Action.Kind),
			"instrument": task.Entry.Name, "discipline": task.Discipline,
			"reversibility": string(task.Entry.Reversibility),
			"target_host":   task.Action.Target.Host, "target_ip": task.Action.Target.IP,
			"target_port": task.Action.Target.Port, "target_scheme": task.Action.Target.Scheme,
			"timeout_seconds": task.TimeoutSeconds,
		}
		if err := inv.UpsertNode(GraphNode{
			ID: taskNode, Type: "task", Label: task.ID,
			Attributes: attrs, Provenance: taskProv, CreatedAt: now.UTC(),
		}, now); err != nil {
			return err
		}
		if err := inv.UpsertEdge(GraphEdge{From: planNode, Rel: "contains", To: taskNode, Provenance: taskProv, CreatedAt: now.UTC()}, now); err != nil {
			return err
		}
		hostID, ipID, portID, err := seedTargetNodes(inv, runID, task.ID, task.Action.Target, taskProv, now)
		if err != nil {
			return err
		}
		for _, id := range []string{hostID, ipID, portID} {
			if id == "" {
				continue
			}
			if err := inv.UpsertEdge(GraphEdge{From: taskNode, Rel: "targets", To: id, Provenance: taskProv, CreatedAt: now.UTC()}, now); err != nil {
				return err
			}
		}
		for _, dep := range task.DependsOn {
			if err := inv.UpsertEdge(GraphEdge{From: taskNode, Rel: "depends_on", To: "task:" + runID + ":" + dep, Provenance: taskProv, CreatedAt: now.UTC()}, now); err != nil {
				return err
			}
		}
	}
	return inv.WriteGraphSnapshot(now)
}

// IngestTaskResult projects a terminal task result into the shared graph.
func IngestTaskResult(inv *Inventory, runID string, task runtimeTask, result TaskResult, now time.Time) error {
	prov := Provenance{
		RunID: runID, TaskID: task.ID, ActionID: task.Action.ID,
		Worker: result.Worker, Source: "swarm-result", At: now.UTC(),
	}
	if task.DefinitionID != "" {
		prov.TaskID = task.DefinitionID
	}
	planProv := Provenance{RunID: runID, TaskID: task.ID, ActionID: task.Action.ID, Source: "swarm-result", At: now.UTC()}
	taskNode := "task:" + runID + ":" + task.ID
	taskAttrs := map[string]any{
		"task_id": task.ID, "action_id": task.Action.ID, "kind": string(task.Action.Kind),
		"instrument": task.Entry.Name, "discipline": task.Discipline,
		"reversibility": task.Entry.Reversibility,
	}
	if task.DefinitionID != "" {
		taskAttrs["definition_id"] = task.DefinitionID
		taskAttrs["node_id"] = task.NodeID
	}
	if err := inv.UpsertNode(GraphNode{
		ID: taskNode, Type: "task", Label: task.ID, Attributes: taskAttrs,
		Provenance: planProv, CreatedAt: now.UTC(),
	}, now); err != nil {
		return err
	}
	var targetIDs []string
	if task.Action.Target.Host != "" || task.Action.Target.IP != "" {
		hostID, ipID, portID, err := seedTargetNodes(inv, runID, task.ID, task.Action.Target, planProv, now)
		if err != nil {
			return err
		}
		for _, id := range []string{hostID, ipID, portID} {
			if id != "" {
				targetIDs = append(targetIDs, id)
			}
		}
	}
	obsID := "observation:" + runID + ":" + task.ID
	attrs := map[string]any{
		"task_id": task.ID, "status": result.Status, "verdict": result.Verdict,
		"checker": result.Checker, "reason": result.Reason, "exit_code": result.ExitCode,
		"timed_out": result.TimedOut, "sandbox": result.Sandbox, "worker": result.Worker,
		"authorization_id": result.AuthorizationID, "action_id": task.Action.ID,
		"action_digest": task.ActionDigest, "attempt_id": result.AttemptID,
		"discipline": task.Discipline, "stdout_digest": result.StdoutDigest,
		"stderr_digest": result.StderrDigest, "stdin_digest": result.StdinDigest,
		"error": result.Error,
	}
	if task.DefinitionID != "" {
		attrs["definition_id"] = task.DefinitionID
		attrs["node_id"] = task.NodeID
	}
	if task.Discipline == DisciplineAgentSocial {
		attrs["activity"] = "agent-social"
	}
	if task.Discipline == DisciplinePivot {
		attrs["activity"] = "pivot"
	}
	var evidence []string
	for _, d := range []string{result.StdoutDigest, result.StderrDigest, result.StdinDigest} {
		if d != "" {
			evidence = append(evidence, d)
		}
	}
	if err := inv.UpsertNode(GraphNode{
		ID: obsID, Type: "observation", Label: task.ID + ":" + result.Status,
		Attributes: attrs, Evidence: evidence, Provenance: prov, CreatedAt: now.UTC(),
	}, now); err != nil {
		return err
	}
	if err := inv.UpsertEdge(GraphEdge{From: obsID, Rel: "derived_from", To: taskNode, Provenance: prov, CreatedAt: now.UTC()}, now); err != nil {
		return err
	}
	if err := inv.UpsertEdge(GraphEdge{From: taskNode, Rel: "produced", To: obsID, Provenance: prov, CreatedAt: now.UTC()}, now); err != nil {
		return err
	}
	actionNode := ""
	if result.AttemptID != "" {
		actionNode = "action:" + runID + ":" + task.ID
		if err := inv.UpsertNode(GraphNode{
			ID: actionNode, Type: "action", Label: task.Action.ID,
			Attributes: map[string]any{
				"action_id": task.Action.ID, "action_digest": task.ActionDigest,
				"attempt_id": result.AttemptID, "kind": string(task.Action.Kind),
				"instrument": task.Entry.Name, "status": result.Status,
				"verdict": result.Verdict, "exit_code": result.ExitCode,
				"discipline": task.Discipline,
			},
			Evidence: evidence, Provenance: prov, CreatedAt: now.UTC(),
		}, now); err != nil {
			return err
		}
		if err := inv.UpsertEdge(GraphEdge{From: taskNode, Rel: "executed", To: actionNode, Provenance: prov, CreatedAt: now.UTC()}, now); err != nil {
			return err
		}
		if err := inv.UpsertEdge(GraphEdge{From: obsID, Rel: "derived_from", To: actionNode, Provenance: prov, CreatedAt: now.UTC()}, now); err != nil {
			return err
		}
		for _, id := range targetIDs {
			if err := inv.UpsertEdge(GraphEdge{From: actionNode, Rel: "targets", To: id, Provenance: prov, CreatedAt: now.UTC()}, now); err != nil {
				return err
			}
		}
	}
	for _, id := range targetIDs {
		if err := inv.UpsertEdge(GraphEdge{From: obsID, Rel: "observed_on", To: id, Provenance: prov, CreatedAt: now.UTC()}, now); err != nil {
			return err
		}
	}
	if task.DefinitionID != "" && task.NodeID != "" {
		if inv.HasNode(task.NodeID) {
			if err := inv.UpsertEdge(GraphEdge{From: taskNode, Rel: "selected_from", To: task.NodeID, Provenance: prov, CreatedAt: now.UTC()}, now); err != nil {
				return err
			}
		}
	}
	for _, d := range evidence {
		evNode := "evidence:" + d
		if err := inv.UpsertNode(GraphNode{
			ID: evNode, Type: "evidence", Label: d[:12],
			Attributes: map[string]any{"digest": d},
			Provenance: prov, CreatedAt: now.UTC(),
		}, now); err != nil {
			return err
		}
		if err := inv.UpsertEdge(GraphEdge{From: obsID, Rel: "evidenced_by", To: evNode, Provenance: prov, CreatedAt: now.UTC()}, now); err != nil {
			return err
		}
		if actionNode != "" {
			if err := inv.UpsertEdge(GraphEdge{From: actionNode, Rel: "evidenced_by", To: evNode, Provenance: prov, CreatedAt: now.UTC()}, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// ApplyEmit renders a task's Emit templates after a successful result.
func ApplyEmit(inv *Inventory, runID string, task runtimeTask, result TaskResult, now time.Time) error {
	if task.Emit == nil || result.Status != "ok" {
		return nil
	}
	values := map[string]string{
		"run_id": runID, "task_id": task.ID, "task_def": task.ID,
		"node_id": task.NodeID, "action_id": task.Action.ID, "action_digest": task.ActionDigest,
		"attempt_id":  result.AttemptID,
		"target.host": task.Action.Target.Host, "target.ip": task.Action.Target.IP,
		"target.port": strconv.Itoa(task.Action.Target.Port), "target.scheme": task.Action.Target.Scheme,
		"result.status": result.Status, "result.verdict": result.Verdict,
		"result.checker": result.Checker, "result.exit_code": strconv.Itoa(result.ExitCode),
		"result.reason": result.Reason, "result.stdout_digest": result.StdoutDigest,
		"result.stderr_digest": result.StderrDigest,
		"observation_id":       "observation:" + runID + ":" + task.ID,
		"task_node_id":         "task:" + runID + ":" + task.ID,
		"action_node_id":       "action:" + runID + ":" + task.ID,
	}
	if task.DefinitionID != "" {
		values["task_def"] = task.DefinitionID
	}
	prov := Provenance{
		RunID: runID, TaskID: task.ID, ActionID: task.Action.ID,
		Worker: result.Worker, Source: "swarm-emit", At: now.UTC(),
	}
	render := func(s string) (string, error) { return renderPlaceholders(s, values) }
	for _, n := range task.Emit.Nodes {
		id, err := render(n.ID)
		if err != nil {
			return err
		}
		typ, err := render(n.Type)
		if err != nil {
			return err
		}
		label, err := render(n.Label)
		if err != nil {
			return err
		}
		attrs := map[string]any{}
		for k, v := range n.Attributes {
			rk, err := render(k)
			if err != nil {
				return err
			}
			rv, err := render(v)
			if err != nil {
				return err
			}
			attrs[rk] = rv
		}
		if len(attrs) == 0 {
			attrs = nil
		}
		if err := inv.UpsertNode(GraphNode{
			ID: id, Type: typ, Label: label, Attributes: attrs,
			Provenance: prov, CreatedAt: now.UTC(),
		}, now); err != nil {
			return fmt.Errorf("emit node: %w", err)
		}
	}
	for _, e := range task.Emit.Edges {
		from, err := render(e.From)
		if err != nil {
			return err
		}
		rel, err := render(e.Rel)
		if err != nil {
			return err
		}
		to, err := render(e.To)
		if err != nil {
			return err
		}
		attrs := map[string]any{}
		for k, v := range e.Attributes {
			rk, err := render(k)
			if err != nil {
				return err
			}
			rv, err := render(v)
			if err != nil {
				return err
			}
			attrs[rk] = rv
		}
		if len(attrs) == 0 {
			attrs = nil
		}
		if err := inv.UpsertEdge(GraphEdge{
			From: from, Rel: rel, To: to, Attributes: attrs,
			Provenance: prov, CreatedAt: now.UTC(),
		}, now); err != nil {
			return fmt.Errorf("emit edge: %w", err)
		}
	}
	return nil
}

func renderPlaceholders(s string, values map[string]string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); {
		if i+1 < len(s) && s[i] == '{' && s[i+1] == '{' {
			end := strings.Index(s[i+2:], "}}")
			if end < 0 {
				return "", fmt.Errorf("unclosed placeholder in %q", s)
			}
			name := strings.TrimSpace(s[i+2 : i+2+end])
			v, ok := values[name]
			if !ok {
				return "", fmt.Errorf("unknown placeholder %q", name)
			}
			b.WriteString(v)
			i = i + 2 + end + 2
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String(), nil
}

func deriveInstanceID(defID, nodeID string) string {
	sum := sha256.Sum256([]byte(nodeID))
	suffix := "--" + hex.EncodeToString(sum[:4])
	base := defID
	maxBase := 64 - len(suffix)
	if len(base) > maxBase {
		base = strings.TrimRight(base[:maxBase], "._-")
		if base == "" {
			base = "inst"
		}
	}
	return base + suffix
}

func sortedInstanceRecords(sp StatePaths, runID string) ([]Instance, error) {
	root := sp.RunInstancesDir(runID)
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("swarm instances: %w", err)
	}
	var out []Instance
	for _, te := range entries {
		if !te.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, te.Name()))
		if err != nil {
			return nil, fmt.Errorf("swarm instances: %w", err)
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
				continue
			}
			var inst Instance
			if err := readJSON(filepath.Join(root, te.Name(), f.Name()), &inst, "swarm instance"); err != nil {
				return nil, err
			}
			if inst.Version != InstanceVersion || inst.InstanceID+".json" != f.Name() || inst.DefinitionID != te.Name() {
				return nil, fmt.Errorf("swarm instance identity mismatch")
			}
			out = append(out, inst)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DefinitionID != out[j].DefinitionID {
			return out[i].DefinitionID < out[j].DefinitionID
		}
		return out[i].InstanceID < out[j].InstanceID
	})
	return out, nil
}
