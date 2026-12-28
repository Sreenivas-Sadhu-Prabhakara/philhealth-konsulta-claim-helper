package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/philhealth-konsulta-claim-helper/internal/konsulta"
)

// thePIN is the number used throughout these tests. Several of them assert that
// it never turns up where it should not, so it is written once here.
const thePIN = "01-234567890-1"

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "register.json"))
	if err != nil {
		t.Fatal(err)
	}
	rules, err := konsulta.DefaultRules()
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(store, rules, "built in", fstest.MapFS{}), store
}

func do(t *testing.T, s *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func mustDo(t *testing.T, s *Server, method, path string, body any) map[string]any {
	t.Helper()
	rec := do(t, s, method, path, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s = %d: %s", method, path, rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s returned %s", method, path, rec.Body.String())
	}
	return out
}

func memberBody(pin string) map[string]any {
	return map[string]any{"member": map[string]any{
		"pin":                pin,
		"familyName":         "de la Cruz",
		"givenName":          "María Josefa",
		"middleName":         "Reyes",
		"suffix":             "",
		"sex":                "Female",
		"birthDate":          "1979-06-14",
		"registeredOn":       "2026-01-08",
		"membershipCategory": "Indirect contributor",
		"contact":            "0917 555 0101",
		"address":            "12 Sampaguita St, Santa Rosa, Laguna",
		"privacyConsent":     "recorded",
		"answers": map[string]string{
			"attendingProvider":  "Dr A. Mendoza, PRC 0123456",
			"heightCm":           "154",
			"weightKg":           "61.5",
			"bpSystolic":         "138",
			"bpDiastolic":        "86",
			"pastMedicalHistory": "Type 2 diabetes",
			"familyHistory":      "Mother: hypertension",
			"socialHistory":      "Non-smoker",
			"allergies":          "None reported",
			"riskAssessment":     "done",
			"firstEncounterDate": "2026-01-08",
			"yakapEmpanelment":   "2026-01-08",
		},
	}}
}

// The whole journey a clinic actually makes: register, record what was
// rendered, assemble the claim, read the verdict, export the package.
func TestTheWholeJourney(t *testing.T) {
	s, _ := newTestServer(t)
	const asOf = "?asOf=2026-03-04"

	member := mustDo(t, s, "POST", "/api/member"+asOf, memberBody(thePIN))
	memberRef, _ := member["ref"].(string)
	if memberRef == "" {
		t.Fatalf("no member reference came back: %v", member)
	}

	var serviceRefs []string
	for _, service := range []map[string]any{
		{"memberRef": memberRef, "date": "2026-03-02", "category": "consultation",
			"description": "Follow-up consultation", "quantity": 1, "amount": "250.00",
			"checks": map[string]string{"pcuLiveness": "PCU liveness check done"}},
		{"memberRef": memberRef, "date": "2026-03-02", "category": "screening",
			"description": "Blood pressure and blood sugar screening", "quantity": 1, "amount": "75.50",
			"checks": map[string]string{"pcuLiveness": "PCU liveness check done"}},
	} {
		got := mustDo(t, s, "POST", "/api/service"+asOf, service)
		serviceRefs = append(serviceRefs, got["ref"].(string))
	}

	claim := mustDo(t, s, "POST", "/api/claim"+asOf, map[string]any{"claim": map[string]any{
		"memberRef": memberRef, "periodFrom": "2026-03-01", "periodTo": "2026-03-03",
		"serviceRefs": serviceRefs, "note": "March visit",
	}})
	claimRef := claim["ref"].(string)

	report := mustDo(t, s, "GET", "/api/claim?ref="+claimRef+"&asOf=2026-03-04", nil)
	inner := report["report"].(map[string]any)
	if inner["complete"] != true {
		t.Fatalf("the claim is not complete: %v", inner["counts"])
	}
	if report["totalCentavos"].(float64) != 32550 {
		t.Fatalf("total = %v centavos, want 32550", report["totalCentavos"])
	}
	// Even a complete verdict carries the standing of the rules behind it.
	if !strings.Contains(strings.ToLower(inner["notice"].(string)), "circular no. 2026-0025") {
		t.Fatal("the report came back without its notice")
	}
	if inner["counts"].(map[string]any)["blockingUnverified"].(float64) == 0 {
		t.Fatal("the report does not say how much of its rule set is unsourced")
	}

	// The export: the right name, and a package that reads back.
	rec := do(t, s, "GET", "/api/claim/export?ref="+claimRef+"&asOf=2026-03-04", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("export = %d: %s", rec.Code, rec.Body.String())
	}
	disposition := rec.Header().Get("Content-Disposition")
	if !strings.Contains(disposition, "konsulta-claim-"+claimRef+"-2026-03-04.json") {
		t.Fatalf("Content-Disposition = %q", disposition)
	}
	for _, forbidden := range []string{"234567890", "Cruz", "Josefa"} {
		if strings.Contains(disposition, forbidden) {
			t.Fatalf("the download name %q carries personal data", disposition)
		}
	}
	pkg, err := konsulta.ReadPackage(rec.Body.Bytes())
	if err != nil {
		t.Fatalf("the exported package does not read back: %v", err)
	}
	if pkg.Member.PIN != thePIN {
		t.Fatalf("the package holds the PIN as %q; it must be exactly what was entered", pkg.Member.PIN)
	}
	if pkg.Member.GivenName != "María Josefa" {
		t.Fatalf("the package holds the given name as %q", pkg.Member.GivenName)
	}
	if pkg.Total != 32550 {
		t.Fatalf("the package total is %d centavos", pkg.Total)
	}
}

func TestTheRegisterIsCorrectedNotEdited(t *testing.T) {
	s, store := newTestServer(t)
	const asOf = "?asOf=2026-03-04"

	member := mustDo(t, s, "POST", "/api/member"+asOf, memberBody(thePIN))
	ref := member["ref"].(string)

	// A correction with no reason is refused.
	fixed := memberBody(thePIN)
	fixed["corrects"] = ref
	if rec := do(t, s, "POST", "/api/member"+asOf, fixed); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "has to say why") {
		t.Fatalf("a reasonless correction returned %d: %s", rec.Code, rec.Body.String())
	}

	fixed["reason"] = "family name spelled as it appears on her PhilHealth ID"
	fixed["member"].(map[string]any)["familyName"] = "Dela Cruz"
	corrected := mustDo(t, s, "POST", "/api/member"+asOf, fixed)
	if corrected["ref"] != ref {
		t.Fatalf("the correction landed on record %v, want %v", corrected["ref"], ref)
	}

	var entries int
	var original string
	store.Read(func(l *konsulta.Ledger) {
		entries = len(l.Entries)
		original = l.Entries[0].Member.FamilyName
	})
	if entries != 2 {
		t.Fatalf("the register holds %d entries after one correction", entries)
	}
	if original != "de la Cruz" {
		t.Fatalf("the original entry now reads %q", original)
	}

	detail := mustDo(t, s, "GET", "/api/member?ref="+ref+"&asOf=2026-03-04", nil)
	if detail["member"].(map[string]any)["familyName"] != "Dela Cruz" {
		t.Fatal("the live record did not take the correction")
	}
	history := detail["history"].([]any)
	if len(history) != 2 {
		t.Fatalf("history shows %d entries", len(history))
	}
	if history[1].(map[string]any)["reason"] == "" {
		t.Fatal("the correction shows no reason")
	}

	// Withdrawing takes the record out of the live list and leaves the trail.
	if rec := do(t, s, "POST", "/api/withdraw"+asOf, map[string]any{
		"ref": ref, "reason": "registered twice by mistake"}); rec.Code != http.StatusOK {
		t.Fatalf("withdraw = %d: %s", rec.Code, rec.Body.String())
	}
	state := mustDo(t, s, "GET", "/api/state"+asOf, nil)
	if len(state["members"].([]any)) != 0 {
		t.Fatal("a withdrawn member is still in the list")
	}
	ledger := mustDo(t, s, "GET", "/api/ledger", nil)
	if len(ledger["entries"].([]any)) != 3 {
		t.Fatalf("the trail holds %d entries; nothing is ever deleted", len(ledger["entries"].([]any)))
	}
}

// The PIN belongs in the data file, in the member's own detail view and in the
// export. It does not belong in a list, a trail, or anything a clerk leaves on
// screen.
func TestThePINStaysOutOfTheViewsThatDoNotNeedIt(t *testing.T) {
	s, _ := newTestServer(t)
	const asOf = "?asOf=2026-03-04"

	member := mustDo(t, s, "POST", "/api/member"+asOf, memberBody(thePIN))
	ref := member["ref"].(string)
	mustDo(t, s, "POST", "/api/service"+asOf, map[string]any{
		"memberRef": ref, "date": "2026-03-02", "category": "consultation",
		"description": "Follow-up consultation", "quantity": 1, "amount": "0"})

	for _, path := range []string{"/api/state" + asOf, "/api/ledger"} {
		body := do(t, s, "GET", path, nil).Body.String()
		for _, forbidden := range []string{thePIN, "012345678901", "234567890"} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("%s returns the PIN", path)
			}
		}
		if !strings.Contains(body, "8901") && path == "/api/state"+asOf {
			t.Fatal("the member list shows no masked PIN at all, so two members cannot be told apart")
		}
	}

	// The detail view does carry it: the clerk has to be able to check it
	// against the member's card.
	detail := do(t, s, "GET", "/api/member?ref="+ref+"&asOf=2026-03-04", nil).Body.String()
	if !strings.Contains(detail, thePIN) {
		t.Fatal("the member's own record does not show their PIN")
	}
}

func TestBadRequestsAreRefusedWithSomethingReadable(t *testing.T) {
	s, _ := newTestServer(t)
	const asOf = "?asOf=2026-03-04"
	member := mustDo(t, s, "POST", "/api/member"+asOf, memberBody(thePIN))
	ref := member["ref"].(string)

	cases := []struct {
		name    string
		method  string
		path    string
		body    any
		status  int
		wantHas string
	}{
		{
			name: "an amount with three decimal places", method: "POST", path: "/api/service" + asOf,
			body: map[string]any{"memberRef": ref, "date": "2026-03-02", "category": "consultation",
				"description": "x", "quantity": 1, "amount": "10.125"},
			status: http.StatusBadRequest, wantHas: "two decimal places",
		},
		{
			name: "a category that is not in the requirement set", method: "POST", path: "/api/service" + asOf,
			body: map[string]any{"memberRef": ref, "date": "2026-03-02", "category": "acupuncture",
				"description": "x", "quantity": 1, "amount": "0"},
			status: http.StatusBadRequest, wantHas: "not a service category",
		},
		{
			name: "a service dated in the future", method: "POST", path: "/api/service" + asOf,
			body: map[string]any{"memberRef": ref, "date": "2026-03-05", "category": "consultation",
				"description": "x", "quantity": 1, "amount": "0"},
			status: http.StatusBadRequest, wantHas: "before it is rendered",
		},
		{
			name: "a key this tool does not understand", method: "POST", path: "/api/member" + asOf,
			body:   map[string]any{"member": map[string]any{"pin": thePIN}, "approved": true},
			status: http.StatusBadRequest, wantHas: "could not read the request",
		},
		{
			name: "a member who is not on the register", method: "GET", path: "/api/member?ref=M9999",
			status: http.StatusNotFound, wantHas: "no member record",
		},
		{
			name: "a claim that is not on the register", method: "GET", path: "/api/claim?ref=C9999",
			status: http.StatusNotFound, wantHas: "no claim",
		},
		{
			name: "an as-of date that is not a date", method: "GET", path: "/api/state?asOf=yesterday",
			status: http.StatusBadRequest, wantHas: "YYYY-MM-DD",
		},
		{
			name: "withdrawing something that does not exist", method: "POST", path: "/api/withdraw",
			body: map[string]any{"ref": "S9999", "reason": "x"}, status: http.StatusNotFound, wantHas: "nothing on the register",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := do(t, s, c.method, c.path, c.body)
			if rec.Code != c.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, c.status, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), c.wantHas) {
				t.Fatalf("body %s does not mention %q", rec.Body.String(), c.wantHas)
			}
		})
	}
}

func TestStateCarriesTheRuleSetAndItsStanding(t *testing.T) {
	s, _ := newTestServer(t)
	state := mustDo(t, s, "GET", "/api/state", nil)

	rules := state["rules"].(map[string]any)
	if !strings.Contains(strings.ToLower(rules["notice"].(string)), "circular no. 2026-0025") {
		t.Fatal("the interface is handed a rule set with no notice")
	}
	requirements := rules["requirements"].([]any)
	if len(requirements) == 0 {
		t.Fatal("no requirements came back, so the form cannot be drawn")
	}
	for _, raw := range requirements {
		req := raw.(map[string]any)
		status, _ := req["status"].(string)
		if status != "cited" && status != "unverified" {
			t.Fatalf("requirement %v has status %q", req["id"], status)
		}
		if status == "cited" && strings.TrimSpace(req["source"].(string)) == "" {
			t.Fatalf("requirement %v is cited and quotes nothing", req["id"])
		}
	}
	counts := state["ruleCounts"].(map[string]any)
	if counts["unverified"].(float64) == 0 {
		t.Fatal("the interface is told every requirement is sourced")
	}
	if state["rulesSource"] != "built in" {
		t.Fatalf("rulesSource = %v", state["rulesSource"])
	}
}

func TestNoResponseIsCacheable(t *testing.T) {
	s, _ := newTestServer(t)
	rec := do(t, s, "GET", "/api/state", nil)
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q; health records are not cacheable", rec.Header().Get("Cache-Control"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("the usual headers are missing")
	}
}

// A member's own record is checked against the requirements about the member.
// Whether a claim holds a consultation is a question about a claim.
func TestTheMemberViewDoesNotAskClaimQuestions(t *testing.T) {
	s, _ := newTestServer(t)
	const asOf = "?asOf=2026-03-04"

	member := mustDo(t, s, "POST", "/api/member"+asOf, memberBody(thePIN))
	ref := member["ref"].(string)

	detail := mustDo(t, s, "GET", "/api/member?ref="+ref+"&asOf=2026-03-04", nil)
	report := detail["report"].(map[string]any)
	if report["complete"] != true {
		t.Fatalf("a fully profiled member with no visit yet reads as incomplete: %v", report["counts"])
	}
	for _, raw := range report["findings"].([]any) {
		if raw.(map[string]any)["requirementId"] == "consultationService" {
			t.Fatal("the member's record view asks whether a claim holds a consultation")
		}
	}
	// It still arrives with the standing of the set it came from.
	if !strings.Contains(strings.ToLower(report["notice"].(string)), "circular no. 2026-0025") {
		t.Fatal("the member report lost the notice")
	}

	// The member list agrees with the detail view.
	state := mustDo(t, s, "GET", "/api/state"+asOf, nil)
	summary := state["members"].([]any)[0].(map[string]any)
	if summary["profileGaps"].(float64) != 0 {
		t.Fatalf("the list shows %v profiling gaps for a complete record", summary["profileGaps"])
	}
}
