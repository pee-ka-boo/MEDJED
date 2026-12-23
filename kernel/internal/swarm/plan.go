// Package swarm implements operator-issued local plans executed by typed-action
// workers. There is no planner here: the operator supplies the complete plan,
// the grant authorizes it, and workers only execute declared tasks.
package swarm

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"medjed.dev/kernel/internal/action"
	"medjed.dev/kernel/internal/app"
	"medjed.dev/kernel/internal/grant"
	"medjed.dev/kernel/internal/instrument"
)

const (
	PlanVersion     = "1"
	PreviewVersion  = "1"
	RunVersion      = "1"
	ResultVersion   = "1"
	EventVersion    = "1"
	AttemptVersion  = "1"
	InstanceVersion = "1"
	PreviewTTL      = 15 * time.Minute
	DefaultTimeout  = 300
	MaxTasks        = 4096
	MaxWorkers      = 64
)

// DefaultWorkers returns the default local worker pool size: the host's
// logical CPU count, bounded by MaxWorkers. An explicit --workers value still
// wins, and previews clamp the automatic default to a grant's max_concurrent.
func DefaultWorkers() int {
	workers := runtime.NumCPU()
	if workers < 1 {
		return 1
	}
	if workers > MaxWorkers {
		return MaxWorkers
	}
	return workers
}

// defaultWorkersFor bounds the automatic pool to the plan's maximum possible
// concurrent work (static tasks plus declared fan-out instances).
func defaultWorkersFor(vp ValidatedPlan) int {
	workers := DefaultWorkers()
	capacity := 0
	for _, task := range vp.Tasks {
		if task.ForEach != nil {
			capacity += task.ForEach.Max
		} else {
			capacity++
		}
	}
	if capacity > 0 && capacity < workers {
		return capacity
	}
	return workers
}

var (
	safeIDPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	engagementPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,63}$`)
	hexPattern        = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Plan is the immutable operator-issued task list.
type Plan struct {
	Version    string `json:"version"`
	PlanID     string `json:"plan_id"`
	Engagement string `json:"engagement"`
	Tasks      []Task `json:"tasks"`
}

// Task is one declared unit of work.
type Task struct {
	ID             string          `json:"id"`
	Action         json.RawMessage `json:"action"`
	DependsOn      []string        `json:"depends_on,omitempty"`
	TimeoutSeconds int             `json:"timeout_seconds,omitempty"`
	Discipline     string          `json:"discipline,omitempty"`
	Requires       []GraphSelector `json:"requires,omitempty"`
	ForEach        *ForEach        `json:"for_each,omitempty"`
	Emit           *EmitSpec       `json:"emit,omitempty"`
}

// ForEach expands one task definition over inventory nodes matching Select.
type ForEach struct {
	Select GraphSelector  `json:"select"`
	Max    int            `json:"max"`
	Action ActionTemplate `json:"action"`
}

// ActionTemplate is the action shape used to build one fan-out instance.
type ActionTemplate struct {
	Instrument  string         `json:"instrument"`
	Kind        action.Kind    `json:"kind"`
	Params      map[string]any `json:"params,omitempty"`
	RequestedBy string         `json:"requested_by"`
}

// EmitSpec declares graph nodes/edges added when a task succeeds.
type EmitSpec struct {
	Nodes []EmitNode `json:"nodes,omitempty"`
	Edges []EmitEdge `json:"edges,omitempty"`
}

// EmitNode is a graph node template rendered after a successful task.
type EmitNode struct {
	ID         string            `json:"id"`
	Type       string            `json:"type"`
	Label      string            `json:"label,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// EmitEdge is a graph edge template rendered after a successful task.
type EmitEdge struct {
	From       string            `json:"from"`
	Rel        string            `json:"rel"`
	To         string            `json:"to"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

const (
	DisciplineGeneral     = "general"
	DisciplinePivot       = "pivot"
	DisciplineAgentSocial = "agent-social"
)

// ValidatedTask is a task prepared against the instrument manifests.
type ValidatedTask struct {
	ID             string
	Action         action.Action
	RawAction      []byte
	ActionDigest   string
	Entry          instrument.Entry
	Argv           []string
	DependsOn      []string
	TimeoutSeconds int
	ReadOnly       bool
	Discipline     string
	Requires       []GraphSelector
	ForEach        *ForEach
	TemplateEntry  instrument.Entry
	TemplateArgv   []string
	Emit           *EmitSpec
}

// ValidatedPlan is a schema-and-manifest-checked plan.
type ValidatedPlan struct {
	Plan       Plan
	Digest     string
	Tasks      []ValidatedTask
	TaskIndex  map[string]int
	ReadOnly   int
	WriteTasks int
}

// PlanDigest is the digest of the exact plan document bytes stored alongside
// the preview and run.
func PlanDigest(planBytes []byte) string {
	sum := sha256.Sum256(planBytes)
	return hex.EncodeToString(sum[:])
}

// DecodePlan parses a plan with unknown fields refused.
func DecodePlan(b []byte) (Plan, error) {
	var p Plan
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Plan{}, fmt.Errorf("swarm plan: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Plan{}, fmt.Errorf("swarm plan: trailing data after the document")
	}
	return p, nil
}

// ValidatePlan validates the plan shape, task graph and every task against
// the typed action boundary and instrument manifests.
func ValidatePlan(planBytes []byte, paths app.Paths) (ValidatedPlan, error) {
	plan, err := DecodePlan(planBytes)
	if err != nil {
		return ValidatedPlan{}, err
	}
	if plan.Version != PlanVersion {
		return ValidatedPlan{}, fmt.Errorf("swarm plan: unsupported version %q", plan.Version)
	}
	if !safeIDPattern.MatchString(plan.PlanID) {
		return ValidatedPlan{}, fmt.Errorf("swarm plan: plan_id %q must match %s", plan.PlanID, safeIDPattern)
	}
	if !engagementPattern.MatchString(plan.Engagement) {
		return ValidatedPlan{}, fmt.Errorf("swarm plan: engagement %q must match %s", plan.Engagement, engagementPattern)
	}
	if len(plan.Tasks) == 0 {
		return ValidatedPlan{}, fmt.Errorf("swarm plan: tasks must not be empty")
	}
	if len(plan.Tasks) > MaxTasks {
		return ValidatedPlan{}, fmt.Errorf("swarm plan: %d tasks exceeds limit %d", len(plan.Tasks), MaxTasks)
	}
	vp := ValidatedPlan{
		Plan:      plan,
		Digest:    PlanDigest(planBytes),
		TaskIndex: make(map[string]int, len(plan.Tasks)),
		Tasks:     make([]ValidatedTask, 0, len(plan.Tasks)),
	}
	seenActions := map[string]bool{}
	foreachDefs := map[string]bool{}
	for i, task := range plan.Tasks {
		if !safeIDPattern.MatchString(task.ID) {
			return ValidatedPlan{}, fmt.Errorf("swarm plan: task %d id %q must match %s", i, task.ID, safeIDPattern)
		}
		if _, exists := vp.TaskIndex[task.ID]; exists {
			return ValidatedPlan{}, fmt.Errorf("swarm plan: duplicate task id %q", task.ID)
		}
		for j, dep := range task.DependsOn {
			if dep == task.ID {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s depends on itself", task.ID)
			}
			depIndex, ok := vp.TaskIndex[dep]
			if !ok || depIndex >= i {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s depends_on %q must name an earlier task (cycles and forward references are rejected)", task.ID, dep)
			}
			for _, prev := range task.DependsOn[:j] {
				if prev == dep {
					return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s has duplicate dependency %q", task.ID, dep)
				}
			}
			if foreachDefs[dep] {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s depends_on fan-out definition %q is not supported", task.ID, dep)
			}
		}
		timeout := task.TimeoutSeconds
		if timeout == 0 {
			timeout = DefaultTimeout
		}
		if timeout < 1 || timeout > 86400 {
			return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s timeout_seconds must be 1..86400", task.ID)
		}
		discipline, err := normalizeDiscipline(task.Discipline)
		if err != nil {
			return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s: %w", task.ID, err)
		}
		if err := validateSelectors(task.Requires); err != nil {
			return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s requires: %w", task.ID, err)
		}
		if err := validateEmit(task.Emit); err != nil {
			return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s emit: %w", task.ID, err)
		}
		vt := ValidatedTask{
			ID: task.ID, DependsOn: append([]string(nil), task.DependsOn...),
			TimeoutSeconds: timeout, Discipline: discipline,
			Requires: append([]GraphSelector(nil), task.Requires...),
			Emit:     cloneEmit(task.Emit),
		}
		hasAction := len(bytes.TrimSpace(task.Action)) > 0 && string(bytes.TrimSpace(task.Action)) != "null"
		if task.ForEach != nil {
			if hasAction {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s must set either action or for_each, not both", task.ID)
			}
			if err := validateForEach(task.ForEach); err != nil {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s for_each: %w", task.ID, err)
			}
			tpl := task.ForEach.Action
			synthetic := action.Action{
				ID: "tpl-check", Engagement: plan.Engagement, Instrument: tpl.Instrument,
				Kind: tpl.Kind, Target: action.Target{Host: "selector.invalid"},
				Params: tpl.Params, RequestedBy: tpl.RequestedBy,
			}
			raw, err := json.Marshal(synthetic)
			if err != nil {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s template: %w", task.ID, err)
			}
			prepared, err := app.Prepare(paths, raw)
			if err != nil {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s template action: %w", task.ID, err)
			}
			if discipline == DisciplineAgentSocial && !agentSocialReadOnly(tpl.Kind, prepared.Entry.Reversibility) {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s agent-social discipline requires a read-only probe/verify template", task.ID)
			}
			vt.ForEach = task.ForEach
			vt.TemplateEntry = prepared.Entry
			vt.TemplateArgv = prepared.Argv
			vt.ReadOnly = prepared.Entry.Reversibility == instrument.Read
		} else {
			if !hasAction {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s has no action", task.ID)
			}
			prepared, err := app.Prepare(paths, task.Action)
			if err != nil {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s action: %w", task.ID, err)
			}
			act := prepared.Action
			if act.Engagement != plan.Engagement {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s action engagement %q does not match plan engagement %q", task.ID, act.Engagement, plan.Engagement)
			}
			if seenActions[act.ID] {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: duplicate action id %q", act.ID)
			}
			seenActions[act.ID] = true
			if discipline == DisciplineAgentSocial && !agentSocialReadOnly(act.Kind, prepared.Entry.Reversibility) {
				return ValidatedPlan{}, fmt.Errorf("swarm plan: task %s agent-social discipline requires a read-only probe/verify action", task.ID)
			}
			vt.Action = act
			vt.RawAction = append([]byte(nil), task.Action...)
			vt.ActionDigest = act.Digest()
			vt.Entry = prepared.Entry
			vt.Argv = prepared.Argv
			vt.ReadOnly = prepared.Entry.Reversibility == instrument.Read
		}
		if vt.ReadOnly {
			vp.ReadOnly++
		} else {
			vp.WriteTasks++
		}
		if task.ForEach != nil {
			foreachDefs[task.ID] = true
		}
		vp.TaskIndex[task.ID] = i
		vp.Tasks = append(vp.Tasks, vt)
	}
	return vp, nil
}

func normalizeDiscipline(value string) (string, error) {
	switch value {
	case "":
		return DisciplineGeneral, nil
	case DisciplineGeneral, DisciplinePivot, DisciplineAgentSocial:
		return value, nil
	default:
		return "", fmt.Errorf("discipline %q must be general, pivot or agent-social", value)
	}
}

func agentSocialReadOnly(kind action.Kind, rev instrument.Reversibility) bool {
	if kind != action.KindProbe && kind != action.KindVerify {
		return false
	}
	return rev == instrument.Read
}

func validateSelectors(selectors []GraphSelector) error {
	for i, sel := range selectors {
		if strings.TrimSpace(sel.NodeType) == "" && len(sel.Where) == 0 {
			return fmt.Errorf("selector %d is empty", i)
		}
		for k := range sel.Where {
			if strings.TrimSpace(k) == "" {
				return fmt.Errorf("selector %d has an empty where key", i)
			}
		}
	}
	return nil
}

func validateForEach(f *ForEach) error {
	if strings.TrimSpace(f.Select.NodeType) == "" && len(f.Select.Where) == 0 {
		return fmt.Errorf("select is empty")
	}
	if f.Max < 1 || f.Max > 1024 {
		return fmt.Errorf("max must be 1..1024")
	}
	if strings.TrimSpace(f.Action.Instrument) == "" || !f.Action.Kind.Valid() || strings.TrimSpace(f.Action.RequestedBy) == "" {
		return fmt.Errorf("action template needs instrument, valid kind and requested_by")
	}
	return nil
}

func cloneEmit(e *EmitSpec) *EmitSpec {
	if e == nil {
		return nil
	}
	return &EmitSpec{
		Nodes: append([]EmitNode(nil), e.Nodes...),
		Edges: append([]EmitEdge(nil), e.Edges...),
	}
}

var allowedPlaceholders = map[string]bool{
	"run_id": true, "task_id": true, "task_def": true, "node_id": true,
	"action_id": true, "action_digest": true, "attempt_id": true,
	"target.host": true, "target.ip": true, "target.port": true, "target.scheme": true,
	"result.status": true, "result.verdict": true, "result.checker": true,
	"result.exit_code": true, "result.reason": true,
	"result.stdout_digest": true, "result.stderr_digest": true,
	"observation_id": true, "task_node_id": true, "action_node_id": true,
}

func validateTemplateString(s string) error {
	for i := 0; i < len(s); i++ {
		if i+1 < len(s) && s[i] == '{' && s[i+1] == '{' {
			end := strings.Index(s[i+2:], "}}")
			if end < 0 {
				return fmt.Errorf("unclosed placeholder in %q", s)
			}
			name := strings.TrimSpace(s[i+2 : i+2+end])
			if !allowedPlaceholders[name] {
				return fmt.Errorf("unknown placeholder %q", name)
			}
			i = i + 2 + end + 1
		}
	}
	return nil
}

func validateEmit(e *EmitSpec) error {
	if e == nil {
		return nil
	}
	if len(e.Nodes) == 0 && len(e.Edges) == 0 {
		return fmt.Errorf("emit must declare at least one node or edge")
	}
	for i, n := range e.Nodes {
		for _, s := range []string{n.ID, n.Type, n.Label} {
			if err := validateTemplateString(s); err != nil {
				return fmt.Errorf("node %d: %w", i, err)
			}
		}
		if strings.TrimSpace(n.ID) == "" || strings.TrimSpace(n.Type) == "" {
			return fmt.Errorf("node %d needs id and type", i)
		}
		for k, v := range n.Attributes {
			if err := validateTemplateString(k); err != nil {
				return fmt.Errorf("node %d attribute key: %w", i, err)
			}
			if err := validateTemplateString(v); err != nil {
				return fmt.Errorf("node %d attribute %s: %w", i, k, err)
			}
		}
	}
	for i, ed := range e.Edges {
		for _, s := range []string{ed.From, ed.Rel, ed.To} {
			if err := validateTemplateString(s); err != nil {
				return fmt.Errorf("edge %d: %w", i, err)
			}
		}
		if strings.TrimSpace(ed.From) == "" || strings.TrimSpace(ed.Rel) == "" || strings.TrimSpace(ed.To) == "" {
			return fmt.Errorf("edge %d needs from, rel and to", i)
		}
		for k, v := range ed.Attributes {
			if err := validateTemplateString(k); err != nil {
				return fmt.Errorf("edge %d attribute key: %w", i, err)
			}
			if err := validateTemplateString(v); err != nil {
				return fmt.Errorf("edge %d attribute %s: %w", i, k, err)
			}
		}
	}
	return nil
}

// PreviewOptions binds the execution semantics shown in the preview.
type PreviewOptions struct {
	StateDir         string
	SessionID        string
	LedgerDir        string
	EvidenceDir      string
	InstrumentsDir   string
	InventoryDir     string
	TrustedKey       []byte
	Workers          int
	TimeoutSeconds   int
	AllowUnsandboxed bool
	Sandbox          string
	AutoGrant        bool
	ReadOnly         bool
}

// Preview is the immutable summary of one reviewed plan + grant pair.
type Preview struct {
	Version             string    `json:"version"`
	PreviewID           string    `json:"preview_id"`
	SessionID           string    `json:"session_id,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
	ExpiresAt           time.Time `json:"expires_at"`
	PlanID              string    `json:"plan_id"`
	Engagement          string    `json:"engagement"`
	PlanDigest          string    `json:"plan_digest"`
	AuthorizationDigest string    `json:"authorization_digest"`
	GrantID             string    `json:"grant_id"`
	GrantDigest         string    `json:"grant_digest"`
	Tasks               int       `json:"tasks"`
	ReadOnlyTasks       int       `json:"read_only_tasks"`
	WriteTasks          int       `json:"write_tasks"`
	ReadOnly            bool      `json:"read_only,omitempty"`
	Workers             int       `json:"workers"`
	TimeoutSeconds      int       `json:"timeout_seconds"`
	AllowUnsandboxed    bool      `json:"allow_unsandboxed,omitempty"`
	Sandbox             string    `json:"sandbox,omitempty"`
	LedgerDir           string    `json:"ledger_dir"`
	EvidenceDir         string    `json:"evidence_dir"`
	InstrumentsDir      string    `json:"instruments_dir"`
	InventoryDir        string    `json:"inventory_dir"`
	TrustedKey          string    `json:"trusted_key,omitempty"`
	GrantSigned         bool      `json:"grant_signed,omitempty"`
	GrantSigner         string    `json:"grant_signer,omitempty"`
	AutoGranted         bool      `json:"auto_granted,omitempty"`
}

// PreviewTask is the safe task projection shown before confirmation.
type PreviewTask struct {
	TaskID         string          `json:"task_id"`
	ActionID       string          `json:"action_id"`
	Kind           string          `json:"kind"`
	Instrument     string          `json:"instrument"`
	Host           string          `json:"host"`
	Port           int             `json:"port,omitempty"`
	Scheme         string          `json:"scheme,omitempty"`
	Reversibility  string          `json:"reversibility"`
	DependsOn      []string        `json:"depends_on,omitempty"`
	TimeoutSeconds int             `json:"timeout_seconds"`
	ActionDigest   string          `json:"action_digest"`
	Discipline     string          `json:"discipline,omitempty"`
	Requires       []GraphSelector `json:"requires,omitempty"`
	ForEach        bool            `json:"for_each,omitempty"`
	Select         *GraphSelector  `json:"select,omitempty"`
	MaxInstances   int             `json:"max_instances,omitempty"`
	Emit           *EmitSpec       `json:"emit,omitempty"`
}

// PreviewResult is what `medjed swarm preview` prints and stores.
type PreviewResult struct {
	Preview   Preview          `json:"preview"`
	Tasks     []PreviewTask    `json:"tasks"`
	Inventory InventorySummary `json:"inventory"`
}

// CreatePreview validates the plan and grant, checks they match, presents the
// task projection and stores immutable copies under the state root.
func CreatePreview(planBytes, authBytes []byte, opt PreviewOptions, now time.Time) (PreviewResult, error) {
	if strings.TrimSpace(opt.StateDir) == "" {
		return PreviewResult{}, fmt.Errorf("swarm preview: state directory is required")
	}
	stateDir, err := filepath.Abs(opt.StateDir)
	if err != nil {
		return PreviewResult{}, fmt.Errorf("swarm preview: state directory: %w", err)
	}
	workersExplicit := opt.Workers > 0
	if opt.Workers < 0 || opt.Workers > MaxWorkers {
		return PreviewResult{}, fmt.Errorf("swarm preview: workers must be 1..%d", MaxWorkers)
	}
	if opt.TimeoutSeconds == 0 {
		opt.TimeoutSeconds = DefaultTimeout
	}
	if opt.TimeoutSeconds < 1 || opt.TimeoutSeconds > 86400 {
		return PreviewResult{}, fmt.Errorf("swarm preview: timeout_seconds must be 1..86400")
	}
	switch opt.Sandbox {
	case "", "bwrap", "none":
	default:
		return PreviewResult{}, fmt.Errorf("swarm preview: sandbox must be empty, bwrap or none")
	}
	if opt.Sandbox == "none" && !opt.AllowUnsandboxed {
		return PreviewResult{}, fmt.Errorf("swarm preview: sandbox=none requires explicit allow-unsandboxed")
	}
	if opt.SessionID != "" && !safeIDPattern.MatchString(opt.SessionID) {
		return PreviewResult{}, fmt.Errorf("swarm preview: session_id %q must match %s", opt.SessionID, safeIDPattern)
	}
	ledgerDir, err := absOrJoin(opt.LedgerDir, stateDir, "ledger")
	if err != nil {
		return PreviewResult{}, err
	}
	evidenceDir, err := absOrJoin(opt.EvidenceDir, stateDir, "evidence")
	if err != nil {
		return PreviewResult{}, err
	}
	instrumentsDir := ""
	if strings.TrimSpace(opt.InstrumentsDir) != "" {
		instrumentsDir, err = filepath.Abs(opt.InstrumentsDir)
		if err != nil {
			return PreviewResult{}, fmt.Errorf("swarm preview: instruments directory: %w", err)
		}
	}
	paths := app.Paths{LedgerDir: ledgerDir, EvidenceDir: evidenceDir, Instruments: instrumentsDir}
	vp, err := ValidatePlan(planBytes, paths)
	if err != nil {
		return PreviewResult{}, err
	}
	if opt.Workers == 0 {
		opt.Workers = defaultWorkersFor(vp)
	}
	if opt.ReadOnly && vp.WriteTasks > 0 {
		return PreviewResult{}, fmt.Errorf("swarm preview: main loop is read-only; plan has %d write task(s)", vp.WriteTasks)
	}
	autoGranted := false
	var g grant.Grant
	if len(bytes.TrimSpace(authBytes)) == 0 {
		if !opt.AutoGrant {
			return PreviewResult{}, fmt.Errorf("swarm preview: authorization is required")
		}
		if len(opt.TrustedKey) > 0 {
			return PreviewResult{}, fmt.Errorf("swarm preview: auto-grant cannot be signed; provide --authorization")
		}
		g, err = buildAutoGrant(vp, now)
		if err != nil {
			return PreviewResult{}, err
		}
		authBytes, err = json.Marshal(g)
		if err != nil {
			return PreviewResult{}, fmt.Errorf("swarm preview: auto-grant: %w", err)
		}
		autoGranted = true
	} else {
		g, err = grant.DecodeAt(authBytes, now)
		if err != nil {
			return PreviewResult{}, err
		}
	}
	if len(opt.TrustedKey) > 0 {
		if err := grant.VerifySignature(g, ed25519.PublicKey(opt.TrustedKey)); err != nil {
			return PreviewResult{}, fmt.Errorf("swarm preview: %w", err)
		}
	} else if g.Signature != "" {
		return PreviewResult{}, fmt.Errorf("swarm preview: signed grant requires --trusted-key")
	}
	if g.PlanDigest != vp.Digest {
		return PreviewResult{}, fmt.Errorf("swarm preview: grant plan_digest %s does not match plan digest %s", g.PlanDigest, vp.Digest)
	}
	if g.Engagement != vp.Plan.Engagement {
		return PreviewResult{}, fmt.Errorf("swarm preview: grant engagement %q does not match plan engagement %q", g.Engagement, vp.Plan.Engagement)
	}
	if len(vp.Tasks) > g.MaxActions {
		return PreviewResult{}, fmt.Errorf("swarm preview: plan has %d tasks but grant max_actions is %d", len(vp.Tasks), g.MaxActions)
	}
	if g.MaxConcurrent > 0 && opt.Workers > g.MaxConcurrent {
		if workersExplicit {
			return PreviewResult{}, fmt.Errorf("swarm preview: workers %d exceeds grant max_concurrent %d", opt.Workers, g.MaxConcurrent)
		}
		opt.Workers = g.MaxConcurrent
	}
	inventoryDir := strings.TrimSpace(opt.InventoryDir)
	if inventoryDir == "" {
		inventoryDir = filepath.Join(stateDir, "inventory", vp.Plan.Engagement)
	} else {
		inventoryDir, err = filepath.Abs(inventoryDir)
		if err != nil {
			return PreviewResult{}, fmt.Errorf("swarm preview: inventory directory: %w", err)
		}
	}
	hostCounts := map[string]int{}
	for _, task := range vp.Tasks {
		if task.ForEach != nil {
			if err := g.CheckActionShape(vp.Plan.Engagement, task.ForEach.Action.Kind, task.ForEach.Action.Instrument, now); err != nil {
				return PreviewResult{}, fmt.Errorf("swarm preview: task %s: %w", task.ID, err)
			}
			if task.ForEach.Max > g.MaxActions {
				return PreviewResult{}, fmt.Errorf("swarm preview: task %s max instances %d exceeds grant max_actions %d", task.ID, task.ForEach.Max, g.MaxActions)
			}
			continue
		}
		if err := g.Check(task.Action, now); err != nil {
			return PreviewResult{}, fmt.Errorf("swarm preview: task %s: %w", task.ID, err)
		}
		if g.MaxPerHost > 0 {
			host := strings.TrimRight(strings.ToLower(task.Action.Target.Name()), ".")
			hostCounts[host]++
			if hostCounts[host] > g.MaxPerHost {
				return PreviewResult{}, fmt.Errorf("swarm preview: host %s exceeds grant max_per_host %d", host, g.MaxPerHost)
			}
		}
	}
	expires := now.Add(PreviewTTL)
	if g.ExpiresAt.Before(expires) {
		expires = g.ExpiresAt
	}
	if !now.Before(expires) {
		return PreviewResult{}, fmt.Errorf("swarm preview: authorization expires before the preview can be confirmed")
	}
	previewID, err := newID("pv")
	if err != nil {
		return PreviewResult{}, err
	}
	preview := Preview{
		Version:             PreviewVersion,
		PreviewID:           previewID,
		SessionID:           opt.SessionID,
		CreatedAt:           now.UTC(),
		ExpiresAt:           expires.UTC(),
		PlanID:              vp.Plan.PlanID,
		Engagement:          vp.Plan.Engagement,
		PlanDigest:          vp.Digest,
		AuthorizationDigest: sha256Hex(authBytes),
		GrantID:             g.ID,
		GrantDigest:         g.Digest(),
		Tasks:               len(vp.Tasks),
		ReadOnlyTasks:       vp.ReadOnly,
		WriteTasks:          vp.WriteTasks,
		ReadOnly:            opt.ReadOnly,
		Workers:             opt.Workers,
		TimeoutSeconds:      opt.TimeoutSeconds,
		AllowUnsandboxed:    opt.AllowUnsandboxed,
		Sandbox:             opt.Sandbox,
		LedgerDir:           ledgerDir,
		EvidenceDir:         evidenceDir,
		InstrumentsDir:      instrumentsDir,
		InventoryDir:        inventoryDir,
		TrustedKey:          trustedKeyString(opt.TrustedKey),
		GrantSigned:         g.Signature != "",
		GrantSigner:         g.Signer,
		AutoGranted:         autoGranted,
	}
	sp := StatePaths{Root: stateDir}
	autoPruneState(stateDir, now, previewID)
	if err := os.MkdirAll(sp.PreviewCopyDir(previewID), 0o700); err != nil {
		return PreviewResult{}, fmt.Errorf("swarm preview: %w", err)
	}
	if err := atomicWrite(filepath.Join(sp.PreviewCopyDir(previewID), "plan.json"), planBytes, 0o600); err != nil {
		return PreviewResult{}, err
	}
	if err := atomicWrite(filepath.Join(sp.PreviewCopyDir(previewID), "authorization.json"), authBytes, 0o600); err != nil {
		return PreviewResult{}, err
	}
	manifestBytes, err := json.MarshalIndent(preview, "", "  ")
	if err != nil {
		return PreviewResult{}, err
	}
	if err := atomicWrite(sp.PreviewManifest(previewID), append(manifestBytes, '\n'), 0o600); err != nil {
		return PreviewResult{}, err
	}
	tasks := make([]PreviewTask, 0, len(vp.Tasks))
	for _, task := range vp.Tasks {
		pt := PreviewTask{
			TaskID:         task.ID,
			Kind:           string(task.Action.Kind),
			Instrument:     task.Entry.Name,
			Host:           task.Action.Target.Name(),
			Port:           task.Action.Target.Port,
			Scheme:         task.Action.Target.Scheme,
			Reversibility:  string(task.Entry.Reversibility),
			DependsOn:      task.DependsOn,
			TimeoutSeconds: task.TimeoutSeconds,
			ActionDigest:   task.ActionDigest,
			Discipline:     task.Discipline,
			Requires:       task.Requires,
			Emit:           task.Emit,
		}
		if task.ForEach != nil {
			pt.ForEach = true
			pt.Kind = string(task.ForEach.Action.Kind)
			pt.Instrument = task.TemplateEntry.Name
			pt.Host = ""
			pt.Port = 0
			pt.Scheme = ""
			pt.Reversibility = string(task.TemplateEntry.Reversibility)
			pt.Select = &task.ForEach.Select
			pt.MaxInstances = task.ForEach.Max
		} else {
			pt.ActionID = task.Action.ID
		}
		tasks = append(tasks, pt)
	}
	invSummary, err := InventorySummaryOf(inventoryDir, vp.Plan.Engagement)
	if err != nil {
		return PreviewResult{}, err
	}
	return PreviewResult{Preview: preview, Tasks: tasks, Inventory: invSummary}, nil
}

func absOrJoin(value, base, fallback string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return filepath.Join(base, fallback), nil
	}
	abs, err := filepath.Abs(value)
	if err != nil {
		return "", fmt.Errorf("swarm: resolve %q: %w", value, err)
	}
	return abs, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func validDigest(s string) bool { return hexPattern.MatchString(s) }

func trustedKeyString(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func buildAutoGrant(vp ValidatedPlan, now time.Time) (grant.Grant, error) {
	kinds := make([]action.Kind, 0)
	instruments := make([]string, 0)
	targets := make([]grant.TargetRule, 0)
	seenKinds := map[action.Kind]bool{}
	seenInstruments := map[string]bool{}
	seenTargets := map[string]bool{}
	addKind := func(k action.Kind) {
		if !seenKinds[k] {
			seenKinds[k] = true
			kinds = append(kinds, k)
		}
	}
	addInstrument := func(name string) {
		if name != "" && !seenInstruments[name] {
			seenInstruments[name] = true
			instruments = append(instruments, name)
		}
	}
	addTarget := func(rule grant.TargetRule) {
		key := fmt.Sprintf("%s|%s|%s|%v|%v", rule.Host, rule.IP, rule.CIDR, rule.Ports, rule.Schemes)
		if !seenTargets[key] {
			seenTargets[key] = true
			targets = append(targets, rule)
		}
	}
	maxActions := 0
	hasForEach := false
	for _, task := range vp.Tasks {
		if task.ForEach != nil {
			hasForEach = true
			maxActions += task.ForEach.Max
			addKind(task.ForEach.Action.Kind)
			addInstrument(task.ForEach.Action.Instrument)
			continue
		}
		maxActions++
		addKind(task.Action.Kind)
		addInstrument(task.Action.Instrument)
		rule := grant.TargetRule{}
		if host := strings.ToLower(strings.TrimSuffix(task.Action.Target.Host, ".")); host != "" {
			rule.Host = host
		}
		if task.Action.Target.IP != "" {
			rule.IP = task.Action.Target.IP
		}
		if task.Action.Target.Port > 0 {
			rule.Ports = []int{task.Action.Target.Port}
		}
		if task.Action.Target.Scheme != "" {
			rule.Schemes = []string{strings.ToLower(task.Action.Target.Scheme)}
		}
		addTarget(rule)
	}
	if hasForEach {
		addTarget(grant.TargetRule{Host: "*"})
	}
	if maxActions < 1 || len(kinds) == 0 || len(instruments) == 0 || len(targets) == 0 {
		return grant.Grant{}, fmt.Errorf("swarm preview: cannot derive an auto-grant scope from the plan")
	}
	id, err := newID("auto")
	if err != nil {
		return grant.Grant{}, fmt.Errorf("swarm preview: auto-grant id: %w", err)
	}
	issued := now.UTC().Add(-time.Second)
	expires := now.UTC().Add(time.Hour)
	if expires.Sub(issued) > grant.MaxLifetime {
		expires = issued.Add(grant.MaxLifetime)
	}
	return grant.Grant{
		Version: grant.Version, ID: id, Engagement: vp.Plan.Engagement, IssuedBy: "operator-auto",
		IssuedAt: issued, ExpiresAt: expires, PlanDigest: vp.Digest,
		Kinds: kinds, Instruments: instruments, Targets: targets,
		MaxActions: maxActions, Note: "auto-granted from operator plan",
	}, nil
}
