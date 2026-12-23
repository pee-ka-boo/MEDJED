// Package grant is the operator authorization bound to one swarm plan.
//
// The grant names what may be done: engagement, plan digest, action kinds,
// instruments, deterministic target rules, validity window, and budgets. The
// kernel checks it at the execution point; the consumption store records what
// budget remains. Missing, malformed, expired, replayed, out-of-scope, or
// over-budget requests fail closed.
package grant

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"medjed.dev/kernel/internal/action"
)

const (
	// Version is the only grant schema this kernel accepts.
	Version = "1"
	// MaxLifetime bounds how long a grant may remain valid.
	MaxLifetime = 24 * time.Hour
	// ClockSkew is the tolerated mismatch for issued_at in the past check.
	ClockSkew = time.Minute
)

var (
	idPattern         = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	engagementPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,63}$`)
	digestPattern     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	hostPattern       = regexp.MustCompile(`^[a-z0-9*][a-z0-9*._-]*$`)
)

// TargetRule is one deterministic scope rule. A rule matches when every
// populated field matches; an empty rule is refused. Host supports a single
// leading "*.domain" wildcard that matches subdomains, not the apex.
type TargetRule struct {
	Host    string   `json:"host,omitempty"`
	IP      string   `json:"ip,omitempty"`
	CIDR    string   `json:"cidr,omitempty"`
	Ports   []int    `json:"ports,omitempty"`
	Schemes []string `json:"schemes,omitempty"`
}

// Grant is the closed authorization document.
type Grant struct {
	Version       string        `json:"version"`
	ID            string        `json:"authorization_id"`
	Engagement    string        `json:"engagement"`
	IssuedBy      string        `json:"issued_by"`
	IssuedAt      time.Time     `json:"issued_at"`
	ExpiresAt     time.Time     `json:"expires_at"`
	PlanDigest    string        `json:"plan_digest"`
	Kinds         []action.Kind `json:"allowed_kinds"`
	Instruments   []string      `json:"allowed_instruments"`
	Targets       []TargetRule  `json:"targets"`
	MaxActions    int           `json:"max_actions"`
	MaxPerHost    int           `json:"max_per_host,omitempty"`
	MaxConcurrent int           `json:"max_concurrent,omitempty"`
	Note          string        `json:"note,omitempty"`
	Signer        string        `json:"signer,omitempty"`
	Signature     string        `json:"signature,omitempty"`
}

// Decode parses a grant with unknown fields refused.
func Decode(b []byte) (Grant, error) {
	return DecodeAt(b, time.Now().UTC())
}

// DecodeAt parses a grant and validates it against an explicit clock.
func DecodeAt(b []byte, now time.Time) (Grant, error) {
	var g Grant
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&g); err != nil {
		return Grant{}, fmt.Errorf("grant: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Grant{}, fmt.Errorf("grant: trailing data after the document")
	}
	if err := g.Validate(now); err != nil {
		return Grant{}, err
	}
	return g, nil
}

// Validate enforces the grant schema and its validity window at now.
func (g Grant) Validate(now time.Time) error {
	if g.Version != Version {
		return fmt.Errorf("grant: unsupported version %q", g.Version)
	}
	if !idPattern.MatchString(g.ID) {
		return fmt.Errorf("grant: authorization_id %q must match %s", g.ID, idPattern)
	}
	if !engagementPattern.MatchString(g.Engagement) {
		return fmt.Errorf("grant: engagement %q must match %s", g.Engagement, engagementPattern)
	}
	if strings.TrimSpace(g.IssuedBy) == "" {
		return fmt.Errorf("grant %s: issued_by is required", g.ID)
	}
	if g.IssuedAt.IsZero() || g.ExpiresAt.IsZero() {
		return fmt.Errorf("grant %s: issued_at and expires_at are required", g.ID)
	}
	if !g.ExpiresAt.After(g.IssuedAt) {
		return fmt.Errorf("grant %s: expires_at must be after issued_at", g.ID)
	}
	if g.ExpiresAt.Sub(g.IssuedAt) > MaxLifetime {
		return fmt.Errorf("grant %s: validity window exceeds %s", g.ID, MaxLifetime)
	}
	if !digestPattern.MatchString(g.PlanDigest) {
		return fmt.Errorf("grant %s: plan_digest must be a 64-character lowercase sha256 hex digest", g.ID)
	}
	if now.Add(ClockSkew).Before(g.IssuedAt) {
		return fmt.Errorf("grant %s: not valid before %s", g.ID, g.IssuedAt.UTC().Format(time.RFC3339))
	}
	if !now.Before(g.ExpiresAt) {
		return fmt.Errorf("grant %s: expired at %s", g.ID, g.ExpiresAt.UTC().Format(time.RFC3339))
	}
	if len(g.Kinds) == 0 {
		return fmt.Errorf("grant %s: allowed_kinds must not be empty", g.ID)
	}
	seenKinds := map[action.Kind]bool{}
	for _, k := range g.Kinds {
		if !k.Valid() {
			return fmt.Errorf("grant %s: unknown action kind %q", g.ID, k)
		}
		if seenKinds[k] {
			return fmt.Errorf("grant %s: duplicate action kind %q", g.ID, k)
		}
		seenKinds[k] = true
	}
	if len(g.Instruments) == 0 {
		return fmt.Errorf("grant %s: allowed_instruments must not be empty", g.ID)
	}
	seenInstruments := map[string]bool{}
	for _, name := range g.Instruments {
		if strings.TrimSpace(name) == "" || strings.ContainsAny(name, " \t\r\n/\\") {
			return fmt.Errorf("grant %s: invalid instrument %q", g.ID, name)
		}
		if seenInstruments[name] {
			return fmt.Errorf("grant %s: duplicate instrument %q", g.ID, name)
		}
		seenInstruments[name] = true
	}
	if len(g.Targets) == 0 {
		return fmt.Errorf("grant %s: targets must not be empty", g.ID)
	}
	for i, rule := range g.Targets {
		if err := rule.validate(); err != nil {
			return fmt.Errorf("grant %s: target rule %d: %w", g.ID, i, err)
		}
	}
	if g.MaxActions <= 0 {
		return fmt.Errorf("grant %s: max_actions must be positive", g.ID)
	}
	if g.MaxPerHost < 0 {
		return fmt.Errorf("grant %s: max_per_host must not be negative", g.ID)
	}
	if g.MaxConcurrent < 0 {
		return fmt.Errorf("grant %s: max_concurrent must not be negative", g.ID)
	}
	if err := validateSignatureShape(g); err != nil {
		return err
	}
	return nil
}

func (r TargetRule) validate() error {
	if r.Host == "" && r.IP == "" && r.CIDR == "" {
		return fmt.Errorf("needs host, ip, or cidr")
	}
	if r.Host != "" {
		host := strings.ToLower(strings.TrimSuffix(r.Host, "."))
		if host != r.Host || !hostPattern.MatchString(host) || strings.Contains(host, "**") {
			return fmt.Errorf("invalid host %q", r.Host)
		}
		if strings.HasPrefix(host, "*.") && len(host) <= 2 {
			return fmt.Errorf("invalid wildcard host %q", r.Host)
		}
		if host != "*" && strings.Contains(host, "*") && !strings.HasPrefix(host, "*.") {
			return fmt.Errorf("invalid wildcard host %q", r.Host)
		}
	}
	if r.IP != "" {
		if net.ParseIP(r.IP) == nil {
			return fmt.Errorf("invalid ip %q", r.IP)
		}
	}
	if r.CIDR != "" {
		if _, _, err := net.ParseCIDR(r.CIDR); err != nil {
			return fmt.Errorf("invalid cidr %q", r.CIDR)
		}
	}
	seenPorts := map[int]bool{}
	for _, port := range r.Ports {
		if port < 1 || port > 65535 {
			return fmt.Errorf("port %d out of range", port)
		}
		if seenPorts[port] {
			return fmt.Errorf("duplicate port %d", port)
		}
		seenPorts[port] = true
	}
	seenSchemes := map[string]bool{}
	for _, scheme := range r.Schemes {
		s := strings.ToLower(scheme)
		if !validScheme(s) {
			return fmt.Errorf("unsupported scheme %q", scheme)
		}
		if seenSchemes[s] {
			return fmt.Errorf("duplicate scheme %q", scheme)
		}
		seenSchemes[s] = true
	}
	return nil
}

// Digest identifies the canonical grant document.
func (g Grant) Digest() string {
	b, err := g.CanonicalBytes()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Check applies the static grant rules to one action at now.
func (g Grant) Check(act action.Action, now time.Time) error {
	if err := g.CheckActionShape(act.Engagement, act.Kind, act.Instrument, now); err != nil {
		return err
	}
	for _, rule := range g.Targets {
		if rule.Match(act.Target) {
			return nil
		}
	}
	return fmt.Errorf("grant %s: target %s:%d is outside the authorized scope", g.ID, act.Target.Name(), act.Target.Port)
}

// CheckActionShape validates the non-target part of an action or template.
// It is used by preview for fan-out templates whose concrete targets come
// from the shared inventory at execution time; every concrete action still
// goes through Check at the execution point.
func (g Grant) CheckActionShape(engagement string, kind action.Kind, instrument string, now time.Time) error {
	if err := g.Validate(now); err != nil {
		return err
	}
	if engagement != g.Engagement {
		return fmt.Errorf("grant %s: engagement %q does not match action engagement %q", g.ID, g.Engagement, engagement)
	}
	if !g.allowsKind(kind) {
		return fmt.Errorf("grant %s: action kind %q is not allowed", g.ID, kind)
	}
	if !g.allowsInstrument(instrument) {
		return fmt.Errorf("grant %s: instrument %q is not allowed", g.ID, instrument)
	}
	return nil
}

func (g Grant) allowsKind(k action.Kind) bool {
	for _, allowed := range g.Kinds {
		if allowed == k {
			return true
		}
	}
	return false
}

func (g Grant) allowsInstrument(name string) bool {
	for _, allowed := range g.Instruments {
		if allowed == "*" || allowed == name {
			return true
		}
	}
	return false
}

// Match reports whether the rule covers the structured target.
func (r TargetRule) Match(t action.Target) bool {
	if r.Host != "" {
		if r.Host == "*" {
			if strings.TrimSpace(t.Host) == "" && strings.TrimSpace(t.IP) == "" {
				return false
			}
		} else if !HostMatches(r.Host, t.Host) {
			return false
		}
	}
	if r.IP != "" || r.CIDR != "" {
		targetIP := strings.TrimSpace(t.IP)
		if targetIP == "" {
			if parsed := net.ParseIP(strings.TrimSpace(t.Host)); parsed != nil {
				targetIP = t.Host
			}
		}
		ip := net.ParseIP(targetIP)
		if ip == nil {
			return false
		}
		matched := false
		if r.IP != "" {
			if allowed := net.ParseIP(r.IP); allowed != nil && allowed.Equal(ip) {
				matched = true
			}
		}
		if r.CIDR != "" {
			if _, network, err := net.ParseCIDR(r.CIDR); err == nil && network.Contains(ip) {
				matched = true
			}
		}
		if !matched {
			return false
		}
	}
	if len(r.Ports) > 0 {
		if t.Port == 0 {
			return false
		}
		found := false
		for _, port := range r.Ports {
			if port == t.Port {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if len(r.Schemes) > 0 {
		scheme := strings.ToLower(strings.TrimSpace(t.Scheme))
		if scheme == "" {
			return false
		}
		found := false
		for _, allowed := range r.Schemes {
			if strings.ToLower(allowed) == scheme {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// HostMatches compares a rule host pattern with a target host. Matching is
// case-insensitive and ignores a trailing dot; "*.example.test" matches
// subdomains only.
func HostMatches(pattern, host string) bool {
	p := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(pattern), "."))
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if p == "" || h == "" {
		return false
	}
	if p == "*" {
		return true
	}
	if strings.HasPrefix(p, "*.") {
		suffix := p[1:] // includes leading dot
		return len(h) > len(suffix) && strings.HasSuffix(h, suffix)
	}
	return p == h
}

func validScheme(s string) bool {
	switch s {
	case "http", "https", "tcp", "udp", "ldap", "ldaps", "ftp", "smb", "ws", "wss":
		return true
	}
	return false
}

// Consumption records one admitted action instance.
type Consumption struct {
	Version      string    `json:"version"`
	GrantID      string    `json:"grant_id"`
	GrantDigest  string    `json:"grant_digest"`
	PlanDigest   string    `json:"plan_digest"`
	Engagement   string    `json:"engagement"`
	ActionID     string    `json:"action_id"`
	ActionDigest string    `json:"action_digest"`
	RunID        string    `json:"run_id,omitempty"`
	TaskID       string    `json:"task_id,omitempty"`
	AttemptID    string    `json:"attempt_id,omitempty"`
	Host         string    `json:"host,omitempty"`
	Kind         string    `json:"kind,omitempty"`
	Instrument   string    `json:"instrument,omitempty"`
	ConsumedAt   time.Time `json:"consumed_at"`
}

// Store is the durable authorization-consumption ledger.
type Store struct{ Dir string }

// Consume atomically admits one action under the grant. The action budget is
// charged at admission, including attempts that later fail; replays are
// refused; host and grant limits are checked under one exclusive lock.
func (s Store) Consume(g Grant, act action.Action, runID, taskID, attemptID string, now time.Time) (Consumption, error) {
	if strings.TrimSpace(s.Dir) == "" {
		return Consumption{}, fmt.Errorf("grant: consumption store directory is required")
	}
	if err := g.Check(act, now); err != nil {
		return Consumption{}, err
	}
	if !digestPattern.MatchString(g.PlanDigest) {
		return Consumption{}, fmt.Errorf("grant %s: plan digest is not bound", g.ID)
	}
	actionDigest := act.Digest()
	if actionDigest == "" {
		return Consumption{}, fmt.Errorf("grant: action %s has no digest", act.ID)
	}
	dir := filepath.Join(s.Dir, "grants", g.ID)
	if err := os.MkdirAll(filepath.Join(dir, "records"), 0o700); err != nil {
		return Consumption{}, fmt.Errorf("grant: %w", err)
	}
	unlock, err := lockFile(filepath.Join(dir, "consume.lock"))
	if err != nil {
		return Consumption{}, err
	}
	defer unlock()

	recordsDir := filepath.Join(dir, "records")
	entries, err := os.ReadDir(recordsDir)
	if err != nil {
		return Consumption{}, fmt.Errorf("grant: read consumption records: %w", err)
	}
	host := normalizeHost(act.Target.Name())
	count := 0
	hostCount := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(recordsDir, entry.Name()))
		if err != nil {
			return Consumption{}, fmt.Errorf("grant: read consumption record: %w", err)
		}
		var rec Consumption
		if err := json.Unmarshal(b, &rec); err != nil {
			return Consumption{}, fmt.Errorf("grant: invalid consumption record %s: %w", entry.Name(), err)
		}
		count++
		if rec.ActionDigest == actionDigest {
			return Consumption{}, fmt.Errorf("grant %s: action %s was already consumed", g.ID, act.ID)
		}
		if g.MaxPerHost > 0 && normalizeHost(rec.Host) == host {
			hostCount++
		}
	}
	if count >= g.MaxActions {
		return Consumption{}, fmt.Errorf("grant %s: max_actions %d reached", g.ID, g.MaxActions)
	}
	if g.MaxPerHost > 0 && hostCount >= g.MaxPerHost {
		return Consumption{}, fmt.Errorf("grant %s: max_per_host %d reached for %s", g.ID, g.MaxPerHost, host)
	}
	rec := Consumption{
		Version:      Version,
		GrantID:      g.ID,
		GrantDigest:  g.Digest(),
		PlanDigest:   g.PlanDigest,
		Engagement:   g.Engagement,
		ActionID:     act.ID,
		ActionDigest: actionDigest,
		RunID:        runID,
		TaskID:       taskID,
		AttemptID:    attemptID,
		Host:         act.Target.Name(),
		Kind:         string(act.Kind),
		Instrument:   act.Instrument,
		ConsumedAt:   now.UTC(),
	}
	payload, err := json.Marshal(rec)
	if err != nil {
		return Consumption{}, fmt.Errorf("grant: %w", err)
	}
	path := filepath.Join(recordsDir, actionDigest+".json")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Consumption{}, fmt.Errorf("grant: consume: %w", err)
	}
	if _, err := f.Write(append(payload, '\n')); err != nil {
		f.Close()
		_ = os.Remove(path)
		return Consumption{}, fmt.Errorf("grant: consume: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		_ = os.Remove(path)
		return Consumption{}, fmt.Errorf("grant: consume: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return Consumption{}, fmt.Errorf("grant: consume: %w", err)
	}
	if d, err := os.Open(recordsDir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return rec, nil
}

func normalizeHost(host string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(host)), ".")
}
