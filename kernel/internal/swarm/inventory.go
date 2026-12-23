package swarm

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"medjed.dev/kernel/internal/action"
)

const (
	InventoryVersion         = "1"
	InventoryOpsVersion      = "1"
	InventorySnapshotVersion = "1"
)

// Provenance records where a shared inventory fact came from.
type Provenance struct {
	RunID    string    `json:"run_id,omitempty"`
	TaskID   string    `json:"task_id,omitempty"`
	ActionID string    `json:"action_id,omitempty"`
	Worker   string    `json:"worker,omitempty"`
	Source   string    `json:"source,omitempty"`
	At       time.Time `json:"at"`
}

// GraphNode is one shared inventory entity.
type GraphNode struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Label      string         `json:"label,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
	Evidence   []string       `json:"evidence,omitempty"`
	Provenance Provenance     `json:"provenance"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at,omitempty"`
}

// GraphEdge is one shared inventory relationship.
type GraphEdge struct {
	From       string         `json:"from"`
	Rel        string         `json:"rel"`
	To         string         `json:"to"`
	Attributes map[string]any `json:"attributes,omitempty"`
	Evidence   []string       `json:"evidence,omitempty"`
	Provenance Provenance     `json:"provenance"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at,omitempty"`
}

// InventoryOp is one hash-chained mutation of the shared inventory.
type InventoryOp struct {
	Version  string     `json:"version"`
	Seq      int64      `json:"seq"`
	At       time.Time  `json:"at"`
	Op       string     `json:"op"`
	Node     *GraphNode `json:"node,omitempty"`
	Edge     *GraphEdge `json:"edge,omitempty"`
	PrevHash string     `json:"prev_hash"`
	Hash     string     `json:"hash"`
}

func (o InventoryOp) ComputeHash() string {
	o.Hash = ""
	b, err := json.Marshal(o)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// InventoryManifest anchors the current shared inventory state.
type InventoryManifest struct {
	Version    string    `json:"version"`
	Engagement string    `json:"engagement"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	OpCount    int64     `json:"op_count"`
	HeadHash   string    `json:"head_hash"`
	NodeCount  int       `json:"node_count"`
	EdgeCount  int       `json:"edge_count"`
}

// GraphSnapshot is the deterministic materialized view of the inventory.
type GraphSnapshot struct {
	Version     string      `json:"version"`
	Engagement  string      `json:"engagement"`
	GeneratedAt time.Time   `json:"generated_at"`
	OpCount     int64       `json:"op_count"`
	HeadHash    string      `json:"head_hash"`
	Nodes       []GraphNode `json:"nodes"`
	Edges       []GraphEdge `json:"edges"`
}

// InventorySummary is shown in preview/status without dumping the whole graph.
type InventorySummary struct {
	Path      string         `json:"path"`
	Exists    bool           `json:"exists"`
	Nodes     int            `json:"nodes"`
	Edges     int            `json:"edges"`
	OpCount   int64          `json:"op_count"`
	HeadHash  string         `json:"head_hash,omitempty"`
	NodeTypes map[string]int `json:"node_types,omitempty"`
}

// Inventory is the shared mission graph store.
type Inventory struct {
	Root       string
	Engagement string
	mu         sync.Mutex
	Nodes      map[string]GraphNode
	Edges      map[string]GraphEdge
	Ops        []InventoryOp
	HeadHash   string
}

// GraphSelector selects inventory nodes for task requirements or fan-out.
type GraphSelector struct {
	NodeType string            `json:"node_type"`
	Where    map[string]string `json:"where,omitempty"`
}

// InventoryPaths lays out the shared inventory directory.
func InventoryPaths(root string) (manifest, ops, graph, lock string) {
	return filepath.Join(root, "manifest.json"),
		filepath.Join(root, "ops.jsonl"),
		filepath.Join(root, "graph.json"),
		filepath.Join(root, "inventory.lock")
}

func edgeKey(e GraphEdge) string {
	return e.From + "\x00" + e.Rel + "\x00" + e.To
}

func nodeValidate(n GraphNode) error {
	if strings.TrimSpace(n.ID) == "" || len(n.ID) > 512 || strings.ContainsAny(n.ID, "\x00\r\n\t") {
		return fmt.Errorf("node id is invalid")
	}
	if strings.TrimSpace(n.Type) == "" || len(n.Type) > 64 {
		return fmt.Errorf("node %s: type is invalid", n.ID)
	}
	for k := range n.Attributes {
		if strings.TrimSpace(k) == "" {
			return fmt.Errorf("node %s: empty attribute key", n.ID)
		}
	}
	return nil
}

func edgeValidate(e GraphEdge) error {
	if strings.TrimSpace(e.From) == "" || strings.TrimSpace(e.To) == "" || strings.TrimSpace(e.Rel) == "" {
		return fmt.Errorf("edge needs from, rel and to")
	}
	if len(e.Rel) > 128 || strings.ContainsAny(e.Rel, "\x00\r\n\t") {
		return fmt.Errorf("edge rel is invalid")
	}
	return nil
}

func readInventoryManifest(path string) (InventoryManifest, bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return InventoryManifest{}, false, nil
		}
		return InventoryManifest{}, false, fmt.Errorf("inventory manifest: %w", err)
	}
	var m InventoryManifest
	if err := decodeStrict(b, &m, "inventory manifest"); err != nil {
		return InventoryManifest{}, false, err
	}
	if m.Version != InventoryVersion {
		return InventoryManifest{}, false, fmt.Errorf("inventory manifest: unsupported version %q", m.Version)
	}
	return m, true, nil
}

// OpenInventory loads or creates a shared inventory graph directory.
func OpenInventory(dir, engagement string, create bool, now time.Time) (*Inventory, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("inventory: directory is required")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("inventory: %w", err)
	}
	manifestPath, opsPath, _, _ := InventoryPaths(abs)
	m, exists, err := readInventoryManifest(manifestPath)
	if err != nil {
		return nil, err
	}
	if !exists {
		if !create {
			return &Inventory{Root: abs, Engagement: engagement, Nodes: map[string]GraphNode{}, Edges: map[string]GraphEdge{}}, nil
		}
		if err := os.MkdirAll(abs, 0o700); err != nil {
			return nil, fmt.Errorf("inventory: %w", err)
		}
		now = now.UTC().Truncate(time.Millisecond)
		if now.IsZero() {
			now = time.Now().UTC().Truncate(time.Millisecond)
		}
		m = InventoryManifest{
			Version: InventoryVersion, Engagement: engagement,
			CreatedAt: now, UpdatedAt: now, HeadHash: "genesis",
		}
		if err := writeJSON(manifestPath, m); err != nil {
			return nil, err
		}
		if err := atomicWrite(opsPath, nil, 0o600); err != nil {
			return nil, err
		}
	} else if engagement != "" && m.Engagement != engagement {
		return nil, fmt.Errorf("inventory %s belongs to engagement %q, not %q", abs, m.Engagement, engagement)
	}
	inv := &Inventory{Root: abs, Engagement: m.Engagement, Nodes: map[string]GraphNode{}, Edges: map[string]GraphEdge{}}
	inv.mu.Lock()
	err = inv.reloadLocked()
	inv.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return inv, nil
}

func (inv *Inventory) reloadLocked() error {
	_, opsPath, _, _ := InventoryPaths(inv.Root)
	ops, err := readInventoryOps(opsPath)
	if err != nil {
		return err
	}
	if err := VerifyInventoryOps(ops); err != nil {
		return err
	}
	nodes := map[string]GraphNode{}
	edges := map[string]GraphEdge{}
	for _, op := range ops {
		switch op.Op {
		case "put_node":
			if op.Node == nil {
				return fmt.Errorf("inventory op %d: put_node has no node", op.Seq)
			}
			nodes[op.Node.ID] = *op.Node
		case "put_edge":
			if op.Edge == nil {
				return fmt.Errorf("inventory op %d: put_edge has no edge", op.Seq)
			}
			edges[edgeKey(*op.Edge)] = *op.Edge
		default:
			return fmt.Errorf("inventory op %d: unknown op %q", op.Seq, op.Op)
		}
	}
	inv.Ops = ops
	inv.Nodes = nodes
	inv.Edges = edges
	inv.HeadHash = "genesis"
	if len(ops) > 0 {
		inv.HeadHash = ops[len(ops)-1].Hash
	}
	return nil
}

func readInventoryOps(path string) ([]InventoryOp, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("inventory ops: %w", err)
	}
	defer f.Close()
	var out []InventoryOp
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var op InventoryOp
		if err := json.Unmarshal(line, &op); err != nil {
			return nil, fmt.Errorf("inventory ops line %d: %w", len(out)+1, err)
		}
		out = append(out, op)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("inventory ops: %w", err)
	}
	return out, nil
}

// VerifyInventoryOps checks sequence and hash-chain integrity.
func VerifyInventoryOps(ops []InventoryOp) error {
	prev := "genesis"
	for i, op := range ops {
		if op.Version != InventoryOpsVersion {
			return fmt.Errorf("inventory op %d: unsupported version %q", i+1, op.Version)
		}
		if op.Seq != int64(i)+1 {
			return fmt.Errorf("inventory op %d: seq %d, want %d", i+1, op.Seq, i+1)
		}
		if op.PrevHash != prev {
			return fmt.Errorf("inventory op %d: prev_hash mismatch", op.Seq)
		}
		if op.Hash == "" || op.Hash != op.ComputeHash() {
			return fmt.Errorf("inventory op %d: hash mismatch", op.Seq)
		}
		prev = op.Hash
	}
	return nil
}

func (inv *Inventory) applyLocked(op InventoryOp, now time.Time) error {
	manifestPath, opsPath, _, lockPath := InventoryPaths(inv.Root)
	unlock, err := lockFile(lockPath)
	if err != nil {
		return err
	}
	defer unlock()
	if err := inv.reloadLocked(); err != nil {
		return err
	}
	// Validate edge endpoints against the current state.
	if op.Op == "put_edge" {
		if op.Edge == nil {
			return fmt.Errorf("inventory: put_edge has no edge")
		}
		if _, ok := inv.Nodes[op.Edge.From]; !ok {
			return fmt.Errorf("inventory: edge from %q does not exist", op.Edge.From)
		}
		if _, ok := inv.Nodes[op.Edge.To]; !ok {
			return fmt.Errorf("inventory: edge to %q does not exist", op.Edge.To)
		}
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	op.Version = InventoryOpsVersion
	op.Seq = int64(len(inv.Ops)) + 1
	op.At = now.UTC().Truncate(time.Millisecond)
	op.PrevHash = inv.HeadHash
	op.Hash = op.ComputeHash()
	b, err := json.Marshal(op)
	if err != nil {
		return fmt.Errorf("inventory: %w", err)
	}
	f, err := os.OpenFile(opsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("inventory: %w", err)
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return fmt.Errorf("inventory: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return fmt.Errorf("inventory: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("inventory: %w", err)
	}
	if err := inv.reloadLocked(); err != nil {
		return err
	}
	m := InventoryManifest{
		Version: InventoryVersion, Engagement: inv.Engagement,
		CreatedAt: now.UTC().Truncate(time.Millisecond), UpdatedAt: op.At,
		OpCount: int64(len(inv.Ops)), HeadHash: inv.HeadHash,
		NodeCount: len(inv.Nodes), EdgeCount: len(inv.Edges),
	}
	old, ok, _ := readInventoryManifest(manifestPath)
	if ok && !old.CreatedAt.IsZero() {
		m.CreatedAt = old.CreatedAt
	}
	return writeJSON(manifestPath, m)
}

// UpsertNode appends a node mutation to the shared graph.
func (inv *Inventory) UpsertNode(n GraphNode, now time.Time) error {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	if err := nodeValidate(n); err != nil {
		return fmt.Errorf("inventory: %w", err)
	}
	// Refresh first so CreatedAt can be preserved and evidence merged.
	if err := inv.reloadLocked(); err != nil {
		return err
	}
	if existing, ok := inv.Nodes[n.ID]; ok {
		if n.CreatedAt.IsZero() {
			n.CreatedAt = existing.CreatedAt
		}
		n.Evidence = mergeStrings(existing.Evidence, n.Evidence)
		if existing.Attributes != nil {
			merged := map[string]any{}
			for k, v := range existing.Attributes {
				merged[k] = v
			}
			for k, v := range n.Attributes {
				merged[k] = v
			}
			n.Attributes = merged
		}
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if n.CreatedAt.IsZero() {
		n.CreatedAt = now.UTC().Truncate(time.Millisecond)
	}
	if n.Provenance.At.IsZero() {
		n.Provenance.At = now.UTC()
	}
	n.UpdatedAt = now.UTC().Truncate(time.Millisecond)
	return inv.applyLocked(InventoryOp{Op: "put_node", At: now, Node: &n}, now)
}

// UpsertEdge appends an edge mutation to the shared graph.
func (inv *Inventory) UpsertEdge(e GraphEdge, now time.Time) error {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	if err := edgeValidate(e); err != nil {
		return fmt.Errorf("inventory: %w", err)
	}
	if err := inv.reloadLocked(); err != nil {
		return err
	}
	if existing, ok := inv.Edges[edgeKey(e)]; ok {
		if e.CreatedAt.IsZero() {
			e.CreatedAt = existing.CreatedAt
		}
		e.Evidence = mergeStrings(existing.Evidence, e.Evidence)
		if existing.Attributes != nil {
			merged := map[string]any{}
			for k, v := range existing.Attributes {
				merged[k] = v
			}
			for k, v := range e.Attributes {
				merged[k] = v
			}
			e.Attributes = merged
		}
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = now.UTC().Truncate(time.Millisecond)
	}
	if e.Provenance.At.IsZero() {
		e.Provenance.At = now.UTC()
	}
	e.UpdatedAt = now.UTC().Truncate(time.Millisecond)
	return inv.applyLocked(InventoryOp{Op: "put_edge", At: now, Edge: &e}, now)
}

func mergeStrings(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string(nil), a...), b...) {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// Snapshot returns the deterministic sorted graph view.
func (inv *Inventory) Snapshot(now time.Time) (GraphSnapshot, error) {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	if err := inv.reloadLocked(); err != nil {
		return GraphSnapshot{}, err
	}
	ids := make([]string, 0, len(inv.Nodes))
	for id := range inv.Nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	nodes := make([]GraphNode, 0, len(ids))
	for _, id := range ids {
		nodes = append(nodes, inv.Nodes[id])
	}
	keys := make([]string, 0, len(inv.Edges))
	for k := range inv.Edges {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	edges := make([]GraphEdge, 0, len(keys))
	for _, k := range keys {
		edges = append(edges, inv.Edges[k])
	}
	return GraphSnapshot{
		Version: InventorySnapshotVersion, Engagement: inv.Engagement,
		GeneratedAt: now.UTC(), OpCount: int64(len(inv.Ops)), HeadHash: inv.HeadHash,
		Nodes: nodes, Edges: edges,
	}, nil
}

// WriteGraphSnapshot persists graph.json for external inspection.
func (inv *Inventory) WriteGraphSnapshot(now time.Time) error {
	snap, err := inv.Snapshot(now)
	if err != nil {
		return err
	}
	_, _, graphPath, _ := InventoryPaths(inv.Root)
	return writeJSON(graphPath, snap)
}

// SelectorMatches reports whether a node satisfies a selector.
func (s GraphSelector) Matches(n GraphNode) bool {
	if strings.TrimSpace(s.NodeType) != "" && !strings.EqualFold(s.NodeType, n.Type) {
		return false
	}
	for k, want := range s.Where {
		var have any
		switch k {
		case "id":
			have = n.ID
		case "type":
			have = n.Type
		case "label":
			have = n.Label
		default:
			var ok bool
			have, ok = n.Attributes[k]
			if !ok {
				return false
			}
		}
		if !attributeEquals(have, want) {
			return false
		}
	}
	return true
}

// Select returns nodes matching the selector in deterministic id order.
func (inv *Inventory) Select(sel GraphSelector) ([]GraphNode, error) {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	if err := inv.reloadLocked(); err != nil {
		return nil, err
	}
	var out []GraphNode
	for _, n := range inv.Nodes {
		if sel.Matches(n) {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// HasNode reports whether a node exists in the current shared graph.
func (inv *Inventory) HasNode(id string) bool {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	if err := inv.reloadLocked(); err != nil {
		return false
	}
	_, ok := inv.Nodes[id]
	return ok
}

// StateInfo returns the current op count and head hash.
func (inv *Inventory) StateInfo() (int, string) {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	if err := inv.reloadLocked(); err != nil {
		return 0, ""
	}
	return len(inv.Ops), inv.HeadHash
}

// Path returns a shortest directed path between two inventory nodes.
func (inv *Inventory) Path(from, to string) ([]string, error) {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	if err := inv.reloadLocked(); err != nil {
		return nil, err
	}
	if _, ok := inv.Nodes[from]; !ok {
		return nil, fmt.Errorf("inventory: source node %q not found", from)
	}
	if _, ok := inv.Nodes[to]; !ok {
		return nil, fmt.Errorf("inventory: destination node %q not found", to)
	}
	if from == to {
		return []string{from}, nil
	}
	adj := map[string][]string{}
	for _, e := range inv.Edges {
		adj[e.From] = append(adj[e.From], e.To)
	}
	for k := range adj {
		sort.Strings(adj[k])
	}
	prev := map[string]string{from: ""}
	queue := []string{from}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, next := range adj[cur] {
			if _, seen := prev[next]; seen {
				continue
			}
			prev[next] = cur
			if next == to {
				var rev []string
				for node := to; node != ""; node = prev[node] {
					rev = append(rev, node)
				}
				out := make([]string, 0, len(rev))
				for i := len(rev) - 1; i >= 0; i-- {
					out = append(out, rev[i])
				}
				return out, nil
			}
			queue = append(queue, next)
		}
	}
	return nil, fmt.Errorf("inventory: no directed path from %q to %q", from, to)
}

func attributeEquals(have any, want string) bool {
	switch v := have.(type) {
	case string:
		return v == want
	case bool:
		return strconv.FormatBool(v) == want
	case float64:
		if math.Trunc(v) == v && math.Abs(v) < 1e15 {
			return strconv.FormatInt(int64(v), 10) == want
		}
		return strconv.FormatFloat(v, 'f', -1, 64) == want
	case json.Number:
		return v.String() == want
	case nil:
		return want == "" || want == "null"
	default:
		return fmt.Sprintf("%v", v) == want
	}
}

// TargetFromNode derives a typed action target from an inventory node.
func TargetFromNode(n GraphNode) (action.Target, error) {
	t := action.Target{}
	attr := func(key string) string {
		if v, ok := n.Attributes[key]; ok && v != nil {
			return fmt.Sprintf("%v", v)
		}
		return ""
	}
	t.Host = attr("host")
	t.IP = attr("ip")
	t.Scheme = attr("scheme")
	if p := attr("port"); p != "" {
		if pv, err := strconv.Atoi(p); err == nil {
			t.Port = pv
		}
	} else if pv, ok := n.Attributes["port"].(float64); ok {
		t.Port = int(pv)
	}
	lowerType := strings.ToLower(n.Type)
	if t.Host == "" && (lowerType == "host" || lowerType == "hostname" || lowerType == "asset") {
		if strings.HasPrefix(n.ID, "host:") {
			t.Host = strings.TrimPrefix(n.ID, "host:")
		}
	}
	if t.IP == "" && lowerType == "ip" && strings.HasPrefix(n.ID, "ip:") {
		t.IP = strings.TrimPrefix(n.ID, "ip:")
	}
	if err := t.Validate(); err != nil {
		return action.Target{}, fmt.Errorf("inventory node %s cannot provide a target: %w", n.ID, err)
	}
	return t, nil
}

// InventorySummaryOf builds the bounded preview/status summary.
func InventorySummaryOf(dir, engagement string) (InventorySummary, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return InventorySummary{}, fmt.Errorf("inventory: %w", err)
	}
	manifestPath, _, _, _ := InventoryPaths(abs)
	_, exists, err := readInventoryManifest(manifestPath)
	if err != nil {
		return InventorySummary{}, err
	}
	if !exists {
		return InventorySummary{Path: abs, Exists: false}, nil
	}
	inv, err := OpenInventory(abs, engagement, false, time.Now().UTC())
	if err != nil {
		return InventorySummary{}, err
	}
	types := map[string]int{}
	for _, n := range inv.Nodes {
		types[n.Type]++
	}
	return InventorySummary{
		Path: abs, Exists: true, Nodes: len(inv.Nodes), Edges: len(inv.Edges),
		OpCount: int64(len(inv.Ops)), HeadHash: inv.HeadHash, NodeTypes: types,
	}, nil
}

// ImportGraphFile imports another inventory graph document (nodes/edges, with
// src/rel/dst or from/rel/to edges) into the shared graph.
func ImportGraphFile(inv *Inventory, path, source string, now time.Time) (int, int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, fmt.Errorf("inventory import: %w", err)
	}
	var doc struct {
		Nodes []map[string]any `json:"nodes"`
		Edges []map[string]any `json:"edges"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return 0, 0, fmt.Errorf("inventory import: %w", err)
	}
	if source == "" {
		source = path
	}
	prov := Provenance{Source: source, At: now.UTC()}
	nodesAdded := 0
	for _, raw := range doc.Nodes {
		n, err := nodeFromImport(raw, prov, now)
		if err != nil {
			return nodesAdded, 0, fmt.Errorf("inventory import node: %w", err)
		}
		if err := inv.UpsertNode(n, now); err != nil {
			return nodesAdded, 0, err
		}
		nodesAdded++
	}
	edgesAdded := 0
	for _, raw := range doc.Edges {
		e, err := edgeFromImport(raw, prov, now)
		if err != nil {
			return nodesAdded, edgesAdded, fmt.Errorf("inventory import edge: %w", err)
		}
		if err := inv.UpsertEdge(e, now); err != nil {
			return nodesAdded, edgesAdded, err
		}
		edgesAdded++
	}
	if err := inv.WriteGraphSnapshot(now); err != nil {
		return nodesAdded, edgesAdded, err
	}
	return nodesAdded, edgesAdded, nil
}

func nodeFromImport(raw map[string]any, prov Provenance, now time.Time) (GraphNode, error) {
	id, _ := raw["id"].(string)
	typ, _ := raw["type"].(string)
	label, _ := raw["label"].(string)
	if id == "" || typ == "" {
		return GraphNode{}, fmt.Errorf("node needs id and type")
	}
	attrs := map[string]any{}
	if a, ok := raw["attributes"].(map[string]any); ok {
		for k, v := range a {
			attrs[k] = v
		}
	}
	for k, v := range raw {
		switch k {
		case "id", "type", "label", "attributes", "evidence", "provenance", "created_at", "updated_at":
			continue
		}
		if _, exists := attrs[k]; !exists {
			attrs[k] = v
		}
	}
	var evidence []string
	if es, ok := raw["evidence"].([]any); ok {
		for _, x := range es {
			if s, ok := x.(string); ok {
				evidence = append(evidence, s)
			}
		}
	}
	if len(attrs) == 0 {
		attrs = nil
	}
	return GraphNode{ID: id, Type: typ, Label: label, Attributes: attrs, Evidence: evidence, Provenance: prov, CreatedAt: now.UTC()}, nil
}

func edgeFromImport(raw map[string]any, prov Provenance, now time.Time) (GraphEdge, error) {
	str := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := raw[k].(string); ok && v != "" {
				return v
			}
		}
		return ""
	}
	from := str("from", "src")
	to := str("to", "dst")
	rel := str("rel", "type")
	if from == "" || to == "" || rel == "" {
		return GraphEdge{}, fmt.Errorf("edge needs from/src, rel/type and to/dst")
	}
	attrs := map[string]any{}
	if a, ok := raw["attributes"].(map[string]any); ok {
		for k, v := range a {
			attrs[k] = v
		}
	}
	for k, v := range raw {
		switch k {
		case "from", "src", "to", "dst", "rel", "type", "attributes", "evidence", "provenance", "created_at", "updated_at":
			continue
		}
		if _, exists := attrs[k]; !exists {
			attrs[k] = v
		}
	}
	var evidence []string
	if es, ok := raw["evidence"].([]any); ok {
		for _, x := range es {
			if s, ok := x.(string); ok {
				evidence = append(evidence, s)
			}
		}
	}
	if len(attrs) == 0 {
		attrs = nil
	}
	return GraphEdge{From: from, Rel: rel, To: to, Attributes: attrs, Evidence: evidence, Provenance: prov, CreatedAt: now.UTC()}, nil
}

// VerifyInventory checks manifest, ops chain, graph snapshot consistency and
// edge endpoint references.
func VerifyInventory(dir, engagement string) (InventorySummary, []string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return InventorySummary{}, nil, fmt.Errorf("inventory: %w", err)
	}
	manifestPath, opsPath, graphPath, _ := InventoryPaths(abs)
	m, exists, err := readInventoryManifest(manifestPath)
	if err != nil {
		return InventorySummary{}, nil, err
	}
	if !exists {
		return InventorySummary{Path: abs, Exists: false}, nil, nil
	}
	if engagement != "" && m.Engagement != engagement {
		return InventorySummary{}, nil, fmt.Errorf("inventory engagement mismatch: %q != %q", m.Engagement, engagement)
	}
	ops, err := readInventoryOps(opsPath)
	if err != nil {
		return InventorySummary{}, nil, err
	}
	if err := VerifyInventoryOps(ops); err != nil {
		return InventorySummary{}, []string{err.Error()}, nil
	}
	nodes := map[string]GraphNode{}
	edges := map[string]GraphEdge{}
	for _, op := range ops {
		switch op.Op {
		case "put_node":
			if op.Node == nil {
				return InventorySummary{}, []string{fmt.Sprintf("op %d: missing node", op.Seq)}, nil
			}
			if err := nodeValidate(*op.Node); err != nil {
				return InventorySummary{}, []string{fmt.Sprintf("op %d: %v", op.Seq, err)}, nil
			}
			nodes[op.Node.ID] = *op.Node
		case "put_edge":
			if op.Edge == nil {
				return InventorySummary{}, []string{fmt.Sprintf("op %d: missing edge", op.Seq)}, nil
			}
			if err := edgeValidate(*op.Edge); err != nil {
				return InventorySummary{}, []string{fmt.Sprintf("op %d: %v", op.Seq, err)}, nil
			}
			edges[edgeKey(*op.Edge)] = *op.Edge
		default:
			return InventorySummary{}, []string{fmt.Sprintf("op %d: unknown op %q", op.Seq, op.Op)}, nil
		}
	}
	var issues []string
	for _, e := range edges {
		if _, ok := nodes[e.From]; !ok {
			issues = append(issues, fmt.Sprintf("edge from %q does not exist", e.From))
		}
		if _, ok := nodes[e.To]; !ok {
			issues = append(issues, fmt.Sprintf("edge to %q does not exist", e.To))
		}
	}
	if m.OpCount != int64(len(ops)) || m.NodeCount != len(nodes) || m.EdgeCount != len(edges) {
		issues = append(issues, "manifest counts do not match ops")
	}
	head := "genesis"
	if len(ops) > 0 {
		head = ops[len(ops)-1].Hash
	}
	if m.HeadHash != head {
		issues = append(issues, "manifest head hash does not match ops")
	}
	if gb, err := os.ReadFile(graphPath); err == nil {
		var snap GraphSnapshot
		if err := decodeStrict(gb, &snap, "inventory graph snapshot"); err != nil {
			issues = append(issues, "graph.json invalid: "+err.Error())
		} else {
			if snap.OpCount != int64(len(ops)) || snap.HeadHash != head || len(snap.Nodes) != len(nodes) || len(snap.Edges) != len(edges) {
				issues = append(issues, "graph.json does not match ops")
			}
			snapNodes := make(map[string]GraphNode, len(snap.Nodes))
			for _, n := range snap.Nodes {
				if _, dup := snapNodes[n.ID]; dup {
					issues = append(issues, fmt.Sprintf("graph.json has duplicate node %q", n.ID))
				}
				snapNodes[n.ID] = n
			}
			snapEdges := make(map[string]GraphEdge, len(snap.Edges))
			for _, e := range snap.Edges {
				key := edgeKey(e)
				if _, dup := snapEdges[key]; dup {
					issues = append(issues, fmt.Sprintf("graph.json has duplicate edge %s -> %s", e.From, e.To))
				}
				snapEdges[key] = e
			}
			if !reflect.DeepEqual(snapNodes, nodes) {
				issues = append(issues, "graph.json nodes do not match ops")
			}
			if !reflect.DeepEqual(snapEdges, edges) {
				issues = append(issues, "graph.json edges do not match ops")
			}
		}
	} else if !os.IsNotExist(err) {
		issues = append(issues, "graph.json unreadable")
	}
	types := map[string]int{}
	for _, n := range nodes {
		types[n.Type]++
	}
	summary := InventorySummary{Path: abs, Exists: true, Nodes: len(nodes), Edges: len(edges), OpCount: int64(len(ops)), HeadHash: head, NodeTypes: types}
	return summary, issues, nil
}
