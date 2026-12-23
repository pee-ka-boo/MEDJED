package grant

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"medjed.dev/kernel/internal/action"
)

func baseGrant(now time.Time) Grant {
	return Grant{
		Version: Version, ID: "grant-01", Engagement: "eng-1", IssuedBy: "operator",
		IssuedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour),
		PlanDigest:  strings.Repeat("a", 64),
		Kinds:       []action.Kind{action.KindProbe, action.KindVerify},
		Instruments: []string{"recon-read"},
		Targets: []TargetRule{
			{Host: "*.test", Ports: []int{443}, Schemes: []string{"https"}},
			{IP: "10.20.30.40"},
			{CIDR: "10.0.0.0/24", Ports: []int{22}},
		},
		MaxActions: 2, MaxPerHost: 1, MaxConcurrent: 2,
	}
}

func act(host, ip string, port int, scheme string) action.Action {
	return action.Action{
		ID: "act-001", Engagement: "eng-1", Instrument: "recon-read",
		Kind: action.KindProbe, Target: action.Target{Host: host, IP: ip, Port: port, Scheme: scheme},
		Params: map[string]any{}, RequestedBy: "operator",
	}
}

func TestGrantScopeMatching(t *testing.T) {
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	g := baseGrant(now)
	if err := g.Check(act("app.test", "", 443, "https"), now); err != nil {
		t.Fatalf("wildcard host should match: %v", err)
	}
	if err := g.Check(act("test", "", 443, "https"), now); err == nil {
		t.Fatal("wildcard must not match apex")
	}
	if err := g.Check(act("app.test", "", 80, "http"), now); err == nil {
		t.Fatal("port/scheme rule must deny mismatch")
	}
	if err := g.Check(act("", "10.20.30.40", 0, ""), now); err != nil {
		t.Fatalf("exact IP should match: %v", err)
	}
	if err := g.Check(act("", "10.0.0.9", 22, ""), now); err != nil {
		t.Fatalf("CIDR+port should match: %v", err)
	}
	if err := g.Check(act("", "10.0.0.9", 23, ""), now); err == nil {
		t.Fatal("CIDR port mismatch must deny")
	}
	if err := g.Check(act("", "10.0.0.9", 0, ""), now); err == nil {
		t.Fatal("port-constrained rule must not match missing port")
	}
	bad := act("app.test", "", 443, "https")
	bad.Engagement = "other"
	if err := g.Check(bad, now); err == nil {
		t.Fatal("engagement mismatch must deny")
	}
	bad = act("app.test", "", 443, "https")
	bad.Kind = action.KindExploit
	if err := g.Check(bad, now); err == nil {
		t.Fatal("kind mismatch must deny")
	}
}

func TestGrantDecodeStrictAndValidation(t *testing.T) {
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	g := baseGrant(now)
	b, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeAt(b, now); err != nil {
		t.Fatalf("valid grant rejected: %v", err)
	}
	var raw map[string]any
	_ = json.Unmarshal(b, &raw)
	raw["unknown"] = true
	bad, _ := json.Marshal(raw)
	if _, err := DecodeAt(bad, now); err == nil {
		t.Fatal("unknown field must be refused")
	}
	g2 := baseGrant(now)
	g2.ExpiresAt = g2.IssuedAt.Add(MaxLifetime + time.Second)
	if err := g2.Validate(now); err == nil {
		t.Fatal("lifetime > max must reject")
	}
	g2 = baseGrant(now)
	g2.Targets = []TargetRule{{Host: "bad host*"}}
	if err := g2.Validate(now); err == nil {
		t.Fatal("bad host must reject")
	}
	g2 = baseGrant(now)
	g2.PlanDigest = "short"
	if err := g2.Validate(now); err == nil {
		t.Fatal("bad plan digest must reject")
	}
	if err := g.Validate(now.Add(2 * time.Hour)); err == nil {
		t.Fatal("expired grant must reject")
	}
	if err := g.Validate(now.Add(-3 * time.Minute)); err == nil {
		t.Fatal("premature grant must reject")
	}
}

func TestConsumeReplayAndBudgets(t *testing.T) {
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	g := baseGrant(now)
	store := Store{Dir: t.TempDir()}
	a1 := act("a.test", "", 443, "https")
	rec, err := store.Consume(g, a1, "run-1", "task-1", "att-1", now)
	if err != nil {
		t.Fatalf("first consume: %v", err)
	}
	if rec.GrantID != g.ID || rec.ActionDigest != a1.Digest() {
		t.Fatalf("record = %+v", rec)
	}
	if _, err := store.Consume(g, a1, "run-1", "task-2", "att-2", now); err == nil {
		t.Fatal("replay must be refused")
	}
	// max_per_host=1 blocks another action on the same host.
	aSame := a1
	aSame.ID = "act-002"
	if _, err := store.Consume(g, aSame, "run-1", "task-3", "att-3", now); err == nil {
		t.Fatal("max_per_host must refuse second action on same host")
	}
	// A different host is allowed as the second and final action.
	a2 := act("b.test", "", 443, "https")
	a2.ID = "act-003"
	if _, err := store.Consume(g, a2, "run-1", "task-4", "att-4", now); err != nil {
		t.Fatalf("second host should fit max_actions=2: %v", err)
	}
	a3 := act("c.test", "", 443, "https")
	a3.ID = "act-004"
	if _, err := store.Consume(g, a3, "run-1", "task-5", "att-5", now); err == nil {
		t.Fatal("max_actions must refuse third action")
	}
}

func TestConsumeConcurrentLastBudgetUnit(t *testing.T) {
	now := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	g := baseGrant(now)
	g.MaxActions = 1
	g.MaxPerHost = 0
	store := Store{Dir: t.TempDir()}
	var wg sync.WaitGroup
	okCount := 0
	var mu sync.Mutex
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			a := act("a.test", "", 443, "https")
			a.ID = "act-" + string(rune('a'+i))
			if _, err := store.Consume(g, a, "run-1", a.ID, "att", now); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if okCount != 1 {
		t.Fatalf("concurrent budget race: %d successes, want 1", okCount)
	}
}

func TestWildcardHostMatchesAny(t *testing.T) {
	rule := TargetRule{Host: "*"}
	if err := rule.validate(); err != nil {
		t.Fatalf("wildcard host validation: %v", err)
	}
	act := action.Action{Target: action.Target{Host: "anything.example", Port: 443, Scheme: "https"}}
	if !rule.Match(act.Target) {
		t.Fatal("wildcard host must match any target host")
	}
}
