package swarm

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// StatePaths lays out one swarm state root.
type StatePaths struct{ Root string }

func (p StatePaths) PreviewsDir() string { return filepath.Join(p.Root, "previews") }
func (p StatePaths) PreviewManifest(id string) string {
	return filepath.Join(p.PreviewsDir(), id+".json")
}
func (p StatePaths) PreviewCopyDir(id string) string { return filepath.Join(p.PreviewsDir(), id) }
func (p StatePaths) RunsDir() string                 { return filepath.Join(p.Root, "runs") }
func (p StatePaths) RunDir(id string) string         { return filepath.Join(p.RunsDir(), id) }
func (p StatePaths) RunManifest(id string) string    { return filepath.Join(p.RunDir(id), "run.json") }
func (p StatePaths) RunPlan(id string) string        { return filepath.Join(p.RunDir(id), "plan.json") }
func (p StatePaths) RunAuthorization(id string) string {
	return filepath.Join(p.RunDir(id), "authorization.json")
}
func (p StatePaths) RunEvents(id string) string     { return filepath.Join(p.RunDir(id), "events.jsonl") }
func (p StatePaths) RunResultsDir(id string) string { return filepath.Join(p.RunDir(id), "results") }
func (p StatePaths) RunResult(id, task string) string {
	return filepath.Join(p.RunResultsDir(id), task+".json")
}
func (p StatePaths) RunAttemptsDir(id string) string { return filepath.Join(p.RunDir(id), "attempts") }
func (p StatePaths) RunTaskAttempts(id, task string) string {
	return filepath.Join(p.RunAttemptsDir(id), task)
}
func (p StatePaths) RunInstancesDir(id string) string {
	return filepath.Join(p.RunDir(id), "instances")
}
func (p StatePaths) RunDefinitionInstances(id, defID string) string {
	return filepath.Join(p.RunInstancesDir(id), defID)
}
func (p StatePaths) RunInstance(id, defID, instID string) string {
	return filepath.Join(p.RunDefinitionInstances(id, defID), instID+".json")
}
func (p StatePaths) RunLocksDir(id string) string { return filepath.Join(p.RunDir(id), "locks") }
func (p StatePaths) RunStateLock(id string) string {
	return filepath.Join(p.RunLocksDir(id), "state.lock")
}
func (p StatePaths) RunEventsLock(id string) string {
	return filepath.Join(p.RunLocksDir(id), "events.lock")
}
func (p StatePaths) RunWriteLock(id string) string {
	return filepath.Join(p.RunLocksDir(id), "write.lock")
}
func (p StatePaths) RunControlDir(id string) string { return filepath.Join(p.RunDir(id), "control") }
func (p StatePaths) RunPauseMarker(id string) string {
	return filepath.Join(p.RunControlDir(id), "pause")
}
func (p StatePaths) RunCancelMarker(id string) string {
	return filepath.Join(p.RunControlDir(id), "cancel")
}
func (p StatePaths) AuthStore() string { return filepath.Join(p.Root, "auth-consumed") }

// Run statuses.
const (
	StatusQueued      = "queued"
	StatusRunning     = "running"
	StatusPausing     = "pausing"
	StatusPaused      = "paused"
	StatusResuming    = "resuming"
	StatusCancelling  = "cancelling"
	StatusCancelled   = "cancelled"
	StatusFinished    = "finished"
	StatusDenied      = "denied"
	StatusReconciling = "reconciling"
)

// Run result classes.
const (
	ResultComplete      = "complete"
	ResultPartial       = "partial"
	ResultFailed        = "failed"
	ResultDenied        = "denied"
	ResultIndeterminate = "indeterminate"
	ResultNone          = "none"
)

// Run is the mutable lifecycle manifest for one started preview.
type Run struct {
	Version             string    `json:"version"`
	RunID               string    `json:"run_id"`
	PreviewID           string    `json:"preview_id"`
	SessionID           string    `json:"session_id,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
	StartedAt           time.Time `json:"started_at,omitempty"`
	FinishedAt          time.Time `json:"finished_at,omitempty"`
	PlanID              string    `json:"plan_id"`
	Engagement          string    `json:"engagement"`
	PlanDigest          string    `json:"plan_digest"`
	AuthorizationDigest string    `json:"authorization_digest"`
	GrantID             string    `json:"grant_id"`
	GrantDigest         string    `json:"grant_digest"`
	LedgerDir           string    `json:"ledger_dir"`
	EvidenceDir         string    `json:"evidence_dir"`
	InstrumentsDir      string    `json:"instruments_dir"`
	InventoryDir        string    `json:"inventory_dir"`
	TrustedKey          string    `json:"trusted_key,omitempty"`
	GrantSigned         bool      `json:"grant_signed,omitempty"`
	GrantSigner         string    `json:"grant_signer,omitempty"`
	Workers             int       `json:"workers"`
	TimeoutSeconds      int       `json:"timeout_seconds"`
	AllowUnsandboxed    bool      `json:"allow_unsandboxed,omitempty"`
	Sandbox             string    `json:"sandbox,omitempty"`
	ReadOnly            bool      `json:"read_only,omitempty"`
	Status              string    `json:"status"`
	Result              string    `json:"result,omitempty"`
	SupervisorPID       int       `json:"supervisor_pid,omitempty"`
}

// Attempt records one claimed execution instance.
type Attempt struct {
	Version      string    `json:"version"`
	AttemptID    string    `json:"attempt_id"`
	TaskID       string    `json:"task_id"`
	ActionID     string    `json:"action_id"`
	ActionDigest string    `json:"action_digest"`
	Worker       string    `json:"worker"`
	PID          int       `json:"pid"`
	StartedAt    time.Time `json:"started_at"`
}

// Instance is one materialized fan-out task derived from an inventory node.
type Instance struct {
	Version        string          `json:"version"`
	InstanceID     string          `json:"instance_id"`
	DefinitionID   string          `json:"definition_id"`
	NodeID         string          `json:"node_id"`
	Action         json.RawMessage `json:"action"`
	ActionID       string          `json:"action_id"`
	ActionDigest   string          `json:"action_digest"`
	Kind           string          `json:"kind"`
	Instrument     string          `json:"instrument"`
	Host           string          `json:"host"`
	Port           int             `json:"port,omitempty"`
	Scheme         string          `json:"scheme,omitempty"`
	Reversibility  string          `json:"reversibility"`
	TimeoutSeconds int             `json:"timeout_seconds"`
	Discipline     string          `json:"discipline,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

// TaskResult is the accepted terminal record for one task.
type TaskResult struct {
	Version         string    `json:"version"`
	TaskID          string    `json:"task_id"`
	Discipline      string    `json:"discipline,omitempty"`
	ActionID        string    `json:"action_id"`
	ActionDigest    string    `json:"action_digest"`
	AttemptID       string    `json:"attempt_id,omitempty"`
	Status          string    `json:"status"`
	Verdict         string    `json:"verdict,omitempty"`
	Checker         string    `json:"checker,omitempty"`
	Reason          string    `json:"reason,omitempty"`
	ExitCode        int       `json:"exit_code,omitempty"`
	TimedOut        bool      `json:"timed_out,omitempty"`
	Sandbox         string    `json:"sandbox,omitempty"`
	StdoutDigest    string    `json:"stdout_digest,omitempty"`
	StderrDigest    string    `json:"stderr_digest,omitempty"`
	StdinDigest     string    `json:"stdin_digest,omitempty"`
	Ledger          string    `json:"ledger,omitempty"`
	Worker          string    `json:"worker"`
	AuthorizationID string    `json:"authorization_id,omitempty"`
	Error           string    `json:"error,omitempty"`
	StartedAt       time.Time `json:"started_at"`
	FinishedAt      time.Time `json:"finished_at"`
}

// Event is one well-formed lifecycle record in the run event log.
type Event struct {
	Version   string    `json:"version"`
	Seq       int64     `json:"seq"`
	At        time.Time `json:"at"`
	Type      string    `json:"type"`
	RunID     string    `json:"run_id"`
	TaskID    string    `json:"task_id,omitempty"`
	AttemptID string    `json:"attempt_id,omitempty"`
	Actor     string    `json:"actor,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	PrevHash  string    `json:"prev_hash"`
	Hash      string    `json:"hash"`
}

func (e Event) ComputeHash() string {
	e.Hash = ""
	b, err := json.Marshal(e)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func newID(prefix string) (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("swarm: random id: %w", err)
	}
	return prefix + "-" + hex.EncodeToString(raw[:]), nil
}

func atomicWrite(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("swarm: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("swarm: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return fmt.Errorf("swarm: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("swarm: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("swarm: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("swarm: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("swarm: %w", err)
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func decodeStrict(data []byte, v any, what string) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("%s: trailing data", what)
	}
	return nil
}

func readJSON(path string, v any, what string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return decodeStrict(b, v, what)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("swarm: marshal: %w", err)
	}
	return atomicWrite(path, append(b, '\n'), 0o600)
}

// LoadPreview reads and validates a stored preview manifest.
func LoadPreview(stateDir, previewID string) (Preview, error) {
	if !strings.HasPrefix(previewID, "pv-") || !safeIDPattern.MatchString(previewID) {
		return Preview{}, fmt.Errorf("swarm preview: invalid preview id %q", previewID)
	}
	sp := StatePaths{Root: stateDir}
	var p Preview
	if err := readJSON(sp.PreviewManifest(previewID), &p, "swarm preview"); err != nil {
		return Preview{}, err
	}
	if p.Version != PreviewVersion || p.PreviewID != previewID {
		return Preview{}, fmt.Errorf("swarm preview: manifest identity mismatch")
	}
	return p, nil
}

// StartPreview creates a run from an unexpired immutable preview and checks
// that no other run is active in this state root.
func StartPreview(stateDir, previewID string, now time.Time) (Run, error) {
	return StartPreviewReadOnly(stateDir, previewID, now, false)
}

// StartPreviewReadOnly starts an unexpired preview and optionally enforces a
// read-only caller policy by rejecting plans that contain write tasks.
func StartPreviewReadOnly(stateDir, previewID string, now time.Time, readOnly bool) (Run, error) {
	stateAbs, err := filepath.Abs(stateDir)
	if err != nil {
		return Run{}, fmt.Errorf("swarm start: %w", err)
	}
	sp := StatePaths{Root: stateAbs}
	p, err := LoadPreview(stateAbs, previewID)
	if err != nil {
		return Run{}, err
	}
	if env := strings.TrimSpace(os.Getenv("MEDJED_SWARM_SESSION")); env != p.SessionID {
		return Run{}, fmt.Errorf("swarm start: session binding mismatch (preview=%q env=%q)", p.SessionID, env)
	}
	if readOnly && p.WriteTasks > 0 {
		return Run{}, fmt.Errorf("swarm start: main loop is read-only; preview has %d write task(s)", p.WriteTasks)
	}
	if !now.Before(p.ExpiresAt) {
		return Run{}, fmt.Errorf("swarm start: preview %s expired at %s; create a new preview", p.PreviewID, p.ExpiresAt.UTC().Format(time.RFC3339))
	}
	planPath := filepath.Join(sp.PreviewCopyDir(previewID), "plan.json")
	authPath := filepath.Join(sp.PreviewCopyDir(previewID), "authorization.json")
	planBytes, err := os.ReadFile(planPath)
	if err != nil {
		return Run{}, fmt.Errorf("swarm start: preview plan: %w", err)
	}
	authBytes, err := os.ReadFile(authPath)
	if err != nil {
		return Run{}, fmt.Errorf("swarm start: preview authorization: %w", err)
	}
	if sha256Hex(planBytes) != p.PlanDigest {
		return Run{}, fmt.Errorf("swarm start: preview plan digest mismatch")
	}
	if sha256Hex(authBytes) != p.AuthorizationDigest {
		return Run{}, fmt.Errorf("swarm start: preview authorization digest mismatch")
	}
	if err := checkNoActiveRun(sp); err != nil {
		return Run{}, err
	}
	autoPruneState(stateDir, now, previewID)
	runID, err := newID("run")
	if err != nil {
		return Run{}, err
	}
	run := Run{
		Version:             RunVersion,
		RunID:               runID,
		PreviewID:           previewID,
		SessionID:           p.SessionID,
		CreatedAt:           now.UTC(),
		PlanID:              p.PlanID,
		Engagement:          p.Engagement,
		PlanDigest:          p.PlanDigest,
		AuthorizationDigest: p.AuthorizationDigest,
		GrantID:             p.GrantID,
		GrantDigest:         p.GrantDigest,
		LedgerDir:           p.LedgerDir,
		EvidenceDir:         p.EvidenceDir,
		InstrumentsDir:      p.InstrumentsDir,
		InventoryDir:        p.InventoryDir,
		TrustedKey:          p.TrustedKey,
		GrantSigned:         p.GrantSigned,
		GrantSigner:         p.GrantSigner,
		Workers:             p.Workers,
		TimeoutSeconds:      p.TimeoutSeconds,
		AllowUnsandboxed:    p.AllowUnsandboxed,
		Sandbox:             p.Sandbox,
		ReadOnly:            p.ReadOnly || readOnly,
		Status:              StatusQueued,
		Result:              ResultNone,
	}
	runDir := sp.RunDir(runID)
	for _, dir := range []string{
		runDir, sp.RunResultsDir(runID), sp.RunAttemptsDir(runID),
		sp.RunLocksDir(runID), sp.RunControlDir(runID), sp.AuthStore(),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return Run{}, fmt.Errorf("swarm start: %w", err)
		}
	}
	if err := atomicWrite(sp.RunPlan(runID), planBytes, 0o600); err != nil {
		return Run{}, err
	}
	if err := atomicWrite(sp.RunAuthorization(runID), authBytes, 0o600); err != nil {
		return Run{}, err
	}
	previewBytes, err := os.ReadFile(sp.PreviewManifest(previewID))
	if err != nil {
		return Run{}, fmt.Errorf("swarm start: %w", err)
	}
	if err := atomicWrite(filepath.Join(runDir, "preview.json"), previewBytes, 0o600); err != nil {
		return Run{}, err
	}
	if err := writeJSON(sp.RunManifest(runID), run); err != nil {
		return Run{}, err
	}
	if err := AppendEvent(sp, runID, Event{Type: "run.created", Actor: "operator", Detail: previewID}); err != nil {
		return Run{}, err
	}
	return run, nil
}

func checkNoActiveRun(sp StatePaths) error {
	entries, err := os.ReadDir(sp.RunsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("swarm start: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		var run Run
		if err := readJSON(sp.RunManifest(entry.Name()), &run, "swarm run"); err != nil {
			return fmt.Errorf("swarm start: existing run %s is unreadable: %w", entry.Name(), err)
		}
		switch run.Status {
		case StatusQueued, StatusRunning, StatusPausing, StatusPaused, StatusResuming, StatusCancelling, StatusReconciling:
			return fmt.Errorf("swarm start: run %s is still active (%s); finish or cancel it first", run.RunID, run.Status)
		}
	}
	return nil
}

// LoadRun reads a run manifest.
func LoadRun(stateDir, runID string) (Run, error) {
	if !strings.HasPrefix(runID, "run-") || !safeIDPattern.MatchString(runID) {
		return Run{}, fmt.Errorf("swarm run: invalid run id %q", runID)
	}
	sp := StatePaths{Root: stateDir}
	var run Run
	if err := readJSON(sp.RunManifest(runID), &run, "swarm run"); err != nil {
		return Run{}, err
	}
	if run.Version != RunVersion || run.RunID != runID {
		return Run{}, fmt.Errorf("swarm run: manifest identity mismatch")
	}
	return run, nil
}

// LatestRun returns the most recently created run, or an error when none exists.
func LatestRun(stateDir string) (Run, error) {
	sp := StatePaths{Root: stateDir}
	entries, err := os.ReadDir(sp.RunsDir())
	if err != nil {
		return Run{}, fmt.Errorf("swarm runs: %w", err)
	}
	var best *Run
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "run-") {
			continue
		}
		run, err := LoadRun(stateDir, entry.Name())
		if err != nil {
			continue
		}
		if best == nil || run.CreatedAt.After(best.CreatedAt) ||
			(run.CreatedAt.Equal(best.CreatedAt) && run.RunID > best.RunID) {
			copy := run
			best = &copy
		}
	}
	if best == nil {
		return Run{}, fmt.Errorf("swarm: no runs found")
	}
	return *best, nil
}

// UpdateRun serializes a read-modify-write of run.json.
func UpdateRun(sp StatePaths, runID string, fn func(*Run) error) (Run, error) {
	unlock, err := lockFile(sp.RunStateLock(runID))
	if err != nil {
		return Run{}, err
	}
	defer unlock()
	var run Run
	if err := readJSON(sp.RunManifest(runID), &run, "swarm run"); err != nil {
		return Run{}, err
	}
	if err := fn(&run); err != nil {
		return run, err
	}
	if err := writeJSON(sp.RunManifest(runID), run); err != nil {
		return run, err
	}
	return run, nil
}

// AppendEvent appends one hash-chained event under an exclusive lock.
func AppendEvent(sp StatePaths, runID string, ev Event) error {
	unlock, err := lockFile(sp.RunEventsLock(runID))
	if err != nil {
		return err
	}
	defer unlock()
	events, err := ReadEvents(sp.RunEvents(runID))
	if err != nil {
		return err
	}
	ev.Version = EventVersion
	ev.RunID = runID
	ev.Seq = int64(len(events)) + 1
	ev.PrevHash = "genesis"
	if len(events) > 0 {
		ev.PrevHash = events[len(events)-1].Hash
	}
	if ev.At.IsZero() {
		ev.At = time.Now().UTC()
	}
	ev.At = ev.At.UTC().Truncate(time.Millisecond)
	if ev.At.IsZero() {
		ev.At = time.Now().UTC().Truncate(time.Millisecond)
	}
	ev.Hash = ev.ComputeHash()
	b, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("swarm event: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(sp.RunEvents(runID)), 0o700); err != nil {
		return fmt.Errorf("swarm event: %w", err)
	}
	f, err := os.OpenFile(sp.RunEvents(runID), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("swarm event: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("swarm event: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("swarm event: %w", err)
	}
	return nil
}

// ReadEvents parses a run's event log.
func ReadEvents(path string) ([]Event, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("swarm events: %w", err)
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev Event
		if err := json.Unmarshal(line, &ev); err != nil {
			return nil, fmt.Errorf("swarm events: line %d: %w", len(out)+1, err)
		}
		out = append(out, ev)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("swarm events: %w", err)
	}
	return out, nil
}

// VerifyEvents checks the event chain.
func VerifyEvents(events []Event) error {
	prev := "genesis"
	for i, ev := range events {
		if ev.Version != EventVersion {
			return fmt.Errorf("event %d: unsupported version %q", i+1, ev.Version)
		}
		if ev.Seq != int64(i)+1 {
			return fmt.Errorf("event %d: seq %d, want %d", i+1, ev.Seq, i+1)
		}
		if ev.PrevHash != prev {
			return fmt.Errorf("event %d: prev_hash mismatch", ev.Seq)
		}
		if ev.Hash == "" || ev.Hash != ev.ComputeHash() {
			return fmt.Errorf("event %d: hash mismatch", ev.Seq)
		}
		prev = ev.Hash
	}
	return nil
}

func readTaskResult(path string) (TaskResult, error) {
	var res TaskResult
	if err := readJSON(path, &res, "swarm result"); err != nil {
		return TaskResult{}, err
	}
	if res.Version != ResultVersion {
		return TaskResult{}, fmt.Errorf("swarm result: unsupported version %q", res.Version)
	}
	return res, nil
}
