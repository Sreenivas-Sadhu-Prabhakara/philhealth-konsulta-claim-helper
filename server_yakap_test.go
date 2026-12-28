package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/philhealth-konsulta-claim-helper/internal/konsulta"
)

func TestServiceChecksAreStoredAndUnknownOnesRefused(t *testing.T) {
	s, _ := newTestServer(t)
	const asOf = "?asOf=2026-03-04"
	ref := mustDo(t, s, "POST", "/api/member"+asOf, memberBody(thePIN))["ref"].(string)

	bad := do(t, s, "POST", "/api/service"+asOf, map[string]any{
		"memberRef": ref, "date": "2026-03-02", "category": "consultation", "description": "Visit", "quantity": 1,
		"checks": map[string]string{"heightCm": "154"},
	})
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("an answer keyed to a member requirement was accepted on a service: %d", bad.Code)
	}

	mustDo(t, s, "POST", "/api/service"+asOf, map[string]any{
		"memberRef": ref, "date": "2026-03-02", "category": "consultation", "description": "Visit", "quantity": 1,
		"checks": map[string]string{"pcuLiveness": "PCU liveness check done"},
	})
	detail := mustDo(t, s, "GET", "/api/member?ref="+ref+"&asOf=2026-03-04", nil)
	service := detail["services"].([]any)[0].(map[string]any)["service"].(map[string]any)
	if service["checks"].(map[string]any)["pcuLiveness"] != "PCU liveness check done" {
		t.Fatalf("the check was not stored: %v", service)
	}
}

// A clinic running its own copy of the old requirement set is told what it
// lacks, and takes the new requirements with one action. Nothing happens to
// its file until it asks.
func TestAnOlderRequirementSetIsFlaggedAndCanBeUpdated(t *testing.T) {
	shipped, err := konsulta.DefaultRules()
	if err != nil {
		t.Fatal(err)
	}
	old := *shipped
	old.Version = "working-interpretation-1"
	old.Requirements = nil
	for _, r := range shipped.Requirements {
		if r.From == "" {
			old.Requirements = append(old.Requirements, r)
		}
	}
	raw, _ := json.MarshalIndent(old, "", "  ")
	dir := t.TempDir()
	path := filepath.Join(dir, "our-rules.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, source, err := loadRules(path)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(filepath.Join(dir, "register.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(store, loaded, source, fstest.MapFS{})

	state := mustDo(t, s, "GET", "/api/state", nil)
	behind := state["rulesBehind"].([]any)
	if len(behind) != 4 {
		t.Fatalf("rulesBehind = %d, want the 4 YAKAP requirements", len(behind))
	}
	for _, raw := range behind {
		req := raw.(map[string]any)
		if req["from"] == "" || req["source"] == "" {
			t.Fatalf("a missing requirement is shown without its date or source: %v", req)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(raw) {
		t.Fatal("the clinic's file changed before it asked")
	}

	got := mustDo(t, s, "POST", "/api/rules/adopt", nil)
	if got["added"].(float64) != 4 {
		t.Fatalf("added = %v", got["added"])
	}
	backup, _ := os.ReadFile(got["backup"].(string))
	if string(backup) != string(raw) {
		t.Fatal("the file as it was was not kept")
	}
	reloaded, _, err := loadRules(path)
	if err != nil {
		t.Fatalf("the updated file does not load: %v", err)
	}
	if len(reloaded.Requirements) != len(shipped.Requirements) || reloaded.Version != "working-interpretation-1" {
		t.Fatalf("the updated file has %d requirements and version %q", len(reloaded.Requirements), reloaded.Version)
	}
	if again := mustDo(t, s, "GET", "/api/state", nil); len(again["rulesBehind"].([]any)) != 0 {
		t.Fatal("the warning stayed after the update")
	}
}

func TestTheBuiltInSetHasNothingToAdopt(t *testing.T) {
	s, _ := newTestServer(t)
	if rec := do(t, s, "POST", "/api/rules/adopt", nil); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "built-in") {
		t.Fatalf("adopt on the built-in set = %d %s", rec.Code, rec.Body.String())
	}
	if behind := mustDo(t, s, "GET", "/api/state", nil)["rulesBehind"].([]any); len(behind) != 0 {
		t.Fatal("the built-in set reports itself as behind")
	}
}
