package swarm

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"medjed.dev/kernel/internal/grant"
	"medjed.dev/kernel/internal/ledger"
)

const CheckpointVersion = "1"

// Checkpoint is a signed snapshot of a run's externally checkable heads. It is
// meant to be stored outside the worker-controlled state root so a coordinated
// rewrite of ledger/events/inventory/results cannot go unnoticed.
type Checkpoint struct {
	Version              string    `json:"version"`
	RunID                string    `json:"run_id"`
	Engagement           string    `json:"engagement"`
	CreatedAt            time.Time `json:"created_at"`
	RunDigest            string    `json:"run_digest"`
	PlanDigest           string    `json:"plan_digest"`
	AuthorizationDigest  string    `json:"authorization_digest"`
	GrantDigest          string    `json:"grant_digest"`
	GrantSigned          bool      `json:"grant_signed,omitempty"`
	GrantSigner          string    `json:"grant_signer,omitempty"`
	RunStatus            string    `json:"run_status"`
	RunResult            string    `json:"run_result,omitempty"`
	LedgerFile           string    `json:"ledger_file,omitempty"`
	LedgerCount          int       `json:"ledger_count"`
	LedgerHead           string    `json:"ledger_head"`
	LedgerDigest         string    `json:"ledger_digest"`
	EventsCount          int64     `json:"events_count"`
	EventsHead           string    `json:"events_head"`
	InventoryOps         int       `json:"inventory_ops"`
	InventoryHead        string    `json:"inventory_head"`
	InventoryNodes       int       `json:"inventory_nodes"`
	InventoryEdges       int       `json:"inventory_edges"`
	InventoryDigest      string    `json:"inventory_digest"`
	InventoryGraphDigest string    `json:"inventory_graph_digest,omitempty"`
	ResultsDigest        string    `json:"results_digest"`
	Signer               string    `json:"signer,omitempty"`
	Signature            string    `json:"signature,omitempty"`
}

// CheckpointVerifyResult reports signature and state comparison separately.
type CheckpointVerifyResult struct {
	OK         bool       `json:"ok"`
	Signature  string     `json:"signature"`
	Checkpoint Checkpoint `json:"checkpoint"`
	Current    Checkpoint `json:"current"`
	Reasons    []string   `json:"reasons,omitempty"`
}

func (c Checkpoint) payload() ([]byte, error) {
	copy := c
	copy.Signature = ""
	return json.Marshal(copy)
}

// SignCheckpoint signs the checkpoint with an Ed25519 operator key.
func SignCheckpoint(c Checkpoint, priv ed25519.PrivateKey) (Checkpoint, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return Checkpoint{}, fmt.Errorf("checkpoint: invalid private key")
	}
	c.Version = CheckpointVersion
	c.Signature = ""
	c.Signer = ""
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return Checkpoint{}, fmt.Errorf("checkpoint: invalid public key")
	}
	c.Signer = grant.KeyID(pub)
	payload, err := c.payload()
	if err != nil {
		return Checkpoint{}, err
	}
	c.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, payload))
	return c, nil
}

// VerifyCheckpointSignature checks the checkpoint's Ed25519 signature.
func VerifyCheckpointSignature(c Checkpoint, pub ed25519.PublicKey) error {
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("checkpoint: invalid trusted public key")
	}
	if strings.TrimSpace(c.Signature) == "" {
		return fmt.Errorf("checkpoint is not signed")
	}
	if c.Signer != "" && c.Signer != grant.KeyID(pub) {
		return fmt.Errorf("checkpoint signer %q does not match trusted key %q", c.Signer, grant.KeyID(pub))
	}
	sig, err := base64.StdEncoding.DecodeString(c.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("checkpoint: malformed signature")
	}
	payload, err := c.payload()
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, payload, sig) {
		return fmt.Errorf("checkpoint: signature verification failed")
	}
	return nil
}

// CreateCheckpoint captures the run's current heads and signs them.
func CreateCheckpoint(stateDir, runID string, priv ed25519.PrivateKey, now time.Time) (Checkpoint, error) {
	raw, err := collectCheckpoint(stateDir, runID, now)
	if err != nil {
		return Checkpoint{}, err
	}
	return SignCheckpoint(raw, priv)
}

func collectCheckpoint(stateDir, runID string, now time.Time) (Checkpoint, error) {
	stateAbs, err := filepath.Abs(stateDir)
	if err != nil {
		return Checkpoint{}, fmt.Errorf("checkpoint: %w", err)
	}
	sp := StatePaths{Root: stateAbs}
	run, err := LoadRun(stateAbs, runID)
	if err != nil {
		return Checkpoint{}, err
	}
	runBytes, err := os.ReadFile(sp.RunManifest(runID))
	if err != nil {
		return Checkpoint{}, fmt.Errorf("checkpoint: run manifest: %w", err)
	}
	c := Checkpoint{
		Version: CheckpointVersion, RunID: run.RunID, Engagement: run.Engagement,
		CreatedAt: now.UTC(), RunDigest: sha256Hex(runBytes),
		PlanDigest: run.PlanDigest, AuthorizationDigest: run.AuthorizationDigest,
		GrantDigest: run.GrantDigest, GrantSigned: run.GrantSigned, GrantSigner: run.GrantSigner,
		RunStatus: run.Status, RunResult: run.Result,
		EventsHead: "genesis", LedgerHead: "genesis", InventoryHead: "genesis",
	}
	ledgerPath := filepath.Join(run.LedgerDir, run.Engagement+".jsonl")
	if b, err := os.ReadFile(ledgerPath); err == nil {
		if _, err := ledger.VerifyFile(ledgerPath); err != nil {
			return Checkpoint{}, fmt.Errorf("checkpoint: ledger: %w", err)
		}
		recs, err := ledger.Read(ledgerPath)
		if err != nil {
			return Checkpoint{}, fmt.Errorf("checkpoint: ledger: %w", err)
		}
		c.LedgerFile = ledgerPath
		c.LedgerCount = len(recs)
		c.LedgerDigest = sha256Hex(b)
		if len(recs) > 0 {
			c.LedgerHead = recs[len(recs)-1].Hash
		}
	} else if !os.IsNotExist(err) {
		return Checkpoint{}, fmt.Errorf("checkpoint: ledger: %w", err)
	} else {
		c.LedgerDigest = sha256Hex(nil)
	}
	events, err := ReadEvents(sp.RunEvents(runID))
	if err != nil {
		return Checkpoint{}, fmt.Errorf("checkpoint: events: %w", err)
	}
	if err := VerifyEvents(events); err != nil {
		return Checkpoint{}, fmt.Errorf("checkpoint: events: %w", err)
	}
	c.EventsCount = int64(len(events))
	if len(events) > 0 {
		c.EventsHead = events[len(events)-1].Hash
	}
	summary, issues, err := VerifyInventory(run.InventoryDir, run.Engagement)
	if err != nil {
		return Checkpoint{}, fmt.Errorf("checkpoint: inventory: %w", err)
	}
	if len(issues) > 0 {
		return Checkpoint{}, fmt.Errorf("checkpoint: inventory issues: %s", strings.Join(issues, "; "))
	}
	if !summary.Exists {
		return Checkpoint{}, fmt.Errorf("checkpoint: inventory missing")
	}
	c.InventoryOps = int(summary.OpCount)
	c.InventoryHead = summary.HeadHash
	c.InventoryNodes = summary.Nodes
	c.InventoryEdges = summary.Edges
	_, opsPath, graphPath, _ := InventoryPaths(run.InventoryDir)
	if b, err := os.ReadFile(opsPath); err == nil {
		c.InventoryDigest = sha256Hex(b)
	} else {
		return Checkpoint{}, fmt.Errorf("checkpoint: inventory ops: %w", err)
	}
	if b, err := os.ReadFile(graphPath); err == nil {
		c.InventoryGraphDigest = sha256Hex(b)
	} else if !os.IsNotExist(err) {
		return Checkpoint{}, fmt.Errorf("checkpoint: inventory graph: %w", err)
	}
	resultsDigest, err := hashResultFiles(sp.RunResultsDir(runID))
	if err != nil {
		return Checkpoint{}, err
	}
	c.ResultsDigest = resultsDigest
	return c, nil
}

func hashResultFiles(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return sha256Hex(nil), nil
		}
		return "", fmt.Errorf("checkpoint: results: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", fmt.Errorf("checkpoint: results: %w", err)
		}
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(b)
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyCheckpoint checks the signature and compares the signed snapshot with
// the current state without modifying it.
func VerifyCheckpoint(stateDir, runID string, checkpointBytes []byte, pub ed25519.PublicKey, now time.Time) (CheckpointVerifyResult, error) {
	var cp Checkpoint
	if err := decodeStrict(checkpointBytes, &cp, "swarm checkpoint"); err != nil {
		return CheckpointVerifyResult{}, err
	}
	if cp.Version != CheckpointVersion {
		return CheckpointVerifyResult{}, fmt.Errorf("checkpoint: unsupported version %q", cp.Version)
	}
	if cp.RunID != "" && runID != "" && cp.RunID != runID {
		return CheckpointVerifyResult{}, fmt.Errorf("checkpoint: run id %q does not match %q", cp.RunID, runID)
	}
	if runID == "" {
		runID = cp.RunID
	}
	cur, err := collectCheckpoint(stateDir, runID, now)
	if err != nil {
		return CheckpointVerifyResult{}, err
	}
	res := CheckpointVerifyResult{Checkpoint: cp, Current: cur}
	if err := VerifyCheckpointSignature(cp, pub); err != nil {
		res.Signature = "fail"
		res.Reasons = append(res.Reasons, err.Error())
	} else {
		res.Signature = "pass"
	}
	compare := func(name, want, got string) {
		if want != got {
			res.Reasons = append(res.Reasons, fmt.Sprintf("%s mismatch: checkpoint=%q current=%q", name, want, got))
		}
	}
	compare("run_id", cp.RunID, cur.RunID)
	compare("engagement", cp.Engagement, cur.Engagement)
	compare("run_digest", cp.RunDigest, cur.RunDigest)
	compare("plan_digest", cp.PlanDigest, cur.PlanDigest)
	compare("authorization_digest", cp.AuthorizationDigest, cur.AuthorizationDigest)
	compare("grant_digest", cp.GrantDigest, cur.GrantDigest)
	compare("run_status", cp.RunStatus, cur.RunStatus)
	compare("run_result", cp.RunResult, cur.RunResult)
	compare("ledger_head", cp.LedgerHead, cur.LedgerHead)
	compare("ledger_digest", cp.LedgerDigest, cur.LedgerDigest)
	compare("events_head", cp.EventsHead, cur.EventsHead)
	compare("inventory_head", cp.InventoryHead, cur.InventoryHead)
	compare("inventory_digest", cp.InventoryDigest, cur.InventoryDigest)
	compare("inventory_graph_digest", cp.InventoryGraphDigest, cur.InventoryGraphDigest)
	compare("results_digest", cp.ResultsDigest, cur.ResultsDigest)
	if cp.LedgerCount != cur.LedgerCount {
		res.Reasons = append(res.Reasons, fmt.Sprintf("ledger_count mismatch: checkpoint=%d current=%d", cp.LedgerCount, cur.LedgerCount))
	}
	if cp.EventsCount != cur.EventsCount {
		res.Reasons = append(res.Reasons, fmt.Sprintf("events_count mismatch: checkpoint=%d current=%d", cp.EventsCount, cur.EventsCount))
	}
	if cp.InventoryOps != cur.InventoryOps || cp.InventoryNodes != cur.InventoryNodes || cp.InventoryEdges != cur.InventoryEdges {
		res.Reasons = append(res.Reasons, "inventory counts mismatch")
	}
	res.OK = len(res.Reasons) == 0
	if res.Reasons == nil {
		res.Reasons = []string{}
	}
	return res, nil
}

// DecodeCheckpoint parses a checkpoint document.
func ReadCheckpoint(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("checkpoint: %w", err)
	}
	var cp Checkpoint
	if err := decodeStrict(b, &cp, "swarm checkpoint"); err != nil {
		return nil, err
	}
	return b, nil
}
