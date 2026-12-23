// Package testutil builds the fixtures the kernel's tests share.
//
// It is a normal package rather than a _test.go file so every package's tests
// can import it; nothing in cmd/ imports it, so it never reaches the binary.
package testutil

import (
	"encoding/json"
	"testing"

	"medjed.dev/kernel/internal/action"
)

// Action is a valid probe action.
func Action() action.Action {
	return action.Action{
		ID:          "act-001",
		Engagement:  "acme-q4",
		Instrument:  "nmap",
		Kind:        action.KindProbe,
		Target:      action.Target{Host: "app.acme.test", IP: "10.20.0.10", Port: 443, Scheme: "https"},
		Params:      map[string]any{"profile": "top100"},
		RequestedBy: "agent",
	}
}

// Mutate applies changes to a copy of the default action.
func Mutate(mutate ...func(*action.Action)) action.Action {
	a := Action()
	for _, m := range mutate {
		m(&a)
	}
	return a
}

// Bytes marshals a value, failing the test on error.
func Bytes(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}
