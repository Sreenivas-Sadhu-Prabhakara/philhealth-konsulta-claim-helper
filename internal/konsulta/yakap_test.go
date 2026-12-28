package konsulta

import (
	"encoding/json"
	"strings"
	"testing"
)

// The YAKAP requirements are dated: each judges only encounters on or after the
// day its rule took effect. These tests pin the last day of the old rule and
// the first day of the new one for each of them.

func serviceOn(date string, checks map[string]string) Service {
	return Service{
		MemberRef: "M0001", Date: MustParseDate(date), Category: "consultation",
		Description: "Consultation", Quantity: 1, Checks: checks,
	}
}

func pcuDone() map[string]string {
	return map[string]string{"pcuLiveness": "PCU liveness check done"}
}

func TestPCUCheckAppliesFromItsEffectiveDate(t *testing.T) {
	rules := shippedRules(t)
	member := completeMember()

	before := Validate(rules, member, []Service{serviceOn("2025-11-15", nil)}, MustParseDate("2025-11-20"))
	if f := findingFor(t, before, "pcuLiveness"); f.Applicable {
		t.Fatalf("an encounter on 2025-11-15, before the PCU rule, was judged against it: %s", f.Detail)
	}

	on := Validate(rules, member, []Service{serviceOn("2025-11-16", nil)}, MustParseDate("2025-11-20"))
	f := findingFor(t, on, "pcuLiveness")
	if !f.Applicable || f.Satisfied || on.Complete {
		t.Fatalf("an encounter on 2025-11-16 with no PCU check passed: %+v", f)
	}
	if !strings.Contains(f.Detail, "Consultation on 2025-11-16") {
		t.Fatalf("the finding does not name the encounter: %s", f.Detail)
	}
	if f.Unverified() {
		t.Fatal("the PCU requirement is sourced but reads as unverified")
	}

	// The PVC fallback the circular allows counts; anything else does not.
	pvc := map[string]string{"pcuLiveness": "PCU could not validate; Patient Verification Code (PVC) validated"}
	if f := findingFor(t, Validate(rules, member, []Service{serviceOn("2026-03-04", pvc)}, MustParseDate(theAsOfDay)), "pcuLiveness"); !f.Satisfied {
		t.Fatalf("a PVC-validated encounter failed: %s", f.Detail)
	}
	manual := map[string]string{"pcuLiveness": "manual ID"}
	if f := findingFor(t, Validate(rules, member, []Service{serviceOn("2026-03-04", manual)}, MustParseDate(theAsOfDay)), "pcuLiveness"); f.Satisfied {
		t.Fatal("an answer that is not one of the options was counted as a PCU check")
	}
}

// One encounter in a claim without the check fails the claim, even when the
// others have it.
func TestPCUCheckIsJudgedOnEveryEncounter(t *testing.T) {
	services := []Service{serviceOn("2026-03-02", pcuDone()), serviceOn("2026-03-03", nil)}
	f := findingFor(t, Validate(shippedRules(t), completeMember(), services, MustParseDate(theAsOfDay)), "pcuLiveness")
	if f.Satisfied || !strings.Contains(f.Detail, "2026-03-03") || strings.Contains(f.Detail, "2026-03-02") {
		t.Fatalf("detail = %q; want the 2026-03-03 encounter named and only it", f.Detail)
	}
}

func TestEmpanelmentAppliesFromFirstJanuary2026(t *testing.T) {
	rules := shippedRules(t)
	member := completeMember()
	member.RegisteredOn = MustParseDate("2025-01-02")
	delete(member.Answers, "yakapEmpanelment")
	delete(member.Answers, "firstEncounterDate")

	old := Validate(rules, member, []Service{serviceOn("2025-12-31", pcuDone())}, MustParseDate("2026-01-05"))
	for _, id := range []string{"yakapEmpanelment", "firstEncounterDate"} {
		if f := findingFor(t, old, id); f.Applicable {
			t.Fatalf("%s was applied to an encounter on 2025-12-31: %s", id, f.Detail)
		}
	}
	if !old.Complete {
		t.Fatalf("a claim made under the old rule changed verdict: %+v", old.Counts)
	}

	now := Validate(rules, member, []Service{serviceOn("2026-01-01", pcuDone())}, MustParseDate("2026-01-05"))
	for _, id := range []string{"yakapEmpanelment", "firstEncounterDate"} {
		if f := findingFor(t, now, id); !f.Applicable || f.Satisfied {
			t.Fatalf("%s did not block an encounter on 2026-01-01: %+v", id, f)
		}
	}
}

func TestEmpanelmentSlipHasToBeThisYears(t *testing.T) {
	rules := shippedRules(t)
	asOf := MustParseDate("2027-02-10")
	services := []Service{serviceOn("2027-02-01", map[string]string{
		"pcuLiveness": "PCU liveness check done", "ehrUploaded": "2027-02-01",
	})}
	cases := []struct {
		signed string
		want   bool
	}{
		{"2026-03-01", false}, // last year's slip
		{"2026-09-30", false}, // the day before the retention window opens
		{"2026-10-01", true},  // the first day of the retention window
		{"2027-01-10", true},  // this year's
		{"2027-02-11", false}, // after the day asked about
	}
	for _, c := range cases {
		member := completeMember()
		member.Answers["yakapEmpanelment"] = c.signed
		f := findingFor(t, Validate(rules, member, services, asOf), "yakapEmpanelment")
		if f.Satisfied != c.want {
			t.Errorf("slip signed %s: satisfied = %v, want %v (%s)", c.signed, f.Satisfied, c.want, f.Detail)
		}
	}
}

// A slip signed from 1 October counts for the next year only when it was a
// retention or transfer for that year: a first empanelment made in the fourth
// quarter lasts to 31 December (PC 2026-0025 V.B.2.j, item k.2 as printed).
// One date cannot tell the two apart, so the finding must not read as a plain
// pass: it carries a note that names the case.
func TestASlipFromTheRenewalWindowCarriesTheFirstEmpanelmentCaveat(t *testing.T) {
	rules := shippedRules(t)
	member := completeMember()
	member.Answers["firstEncounterDate"] = "2026-11-05"
	member.Answers["yakapEmpanelment"] = "2026-11-05"
	checks := pcuDone()
	checks["ehrUploaded"] = "2027-01-05"
	report := Validate(rules, member, []Service{serviceOn("2027-01-05", checks)}, MustParseDate("2027-01-10"))
	f := findingFor(t, report, "yakapEmpanelment")
	if !f.Satisfied || !strings.Contains(f.Warning, "lasts only to 2026-12-31") || !strings.Contains(f.Warning, "2027") {
		t.Fatalf("a slip from the renewal window read as a plain pass: %+v", f)
	}
	if !report.Complete || report.Counts.Warnings != 1 {
		t.Fatalf("complete = %v, warnings = %d; the note must not block", report.Complete, report.Counts.Warnings)
	}
	// A slip of the encounter's own year carries no note.
	member.Answers["yakapEmpanelment"] = "2027-01-05"
	if f := findingFor(t, Validate(rules, member, []Service{serviceOn("2027-01-05", checks)}, MustParseDate("2027-01-10")), "yakapEmpanelment"); !f.Satisfied || f.Warning != "" {
		t.Fatalf("this year's slip: %+v", f)
	}
}

func TestUploadDeadlineAppliesFromFirstJanuary2027(t *testing.T) {
	rules := shippedRules(t)
	member := completeMember()
	member.Answers["yakapEmpanelment"] = "2026-12-01"

	// 31 December 2026: the old rule, under which this tool asks for no
	// upload date. The claim stays complete.
	old := Validate(rules, member, []Service{serviceOn("2026-12-31", pcuDone())}, MustParseDate("2027-01-20"))
	if f := findingFor(t, old, "ehrUploaded"); f.Applicable {
		t.Fatalf("an encounter on 2026-12-31 was judged against the 2027 upload rule: %s", f.Detail)
	}
	if !old.Complete {
		t.Fatalf("a 2026 claim changed verdict: %+v", old.Counts)
	}

	// 1 January 2027: due by 6 January.
	notYet := Validate(rules, member, []Service{serviceOn("2027-01-01", pcuDone())}, MustParseDate("2027-01-03"))
	f := findingFor(t, notYet, "ehrUploaded")
	if f.Satisfied || notYet.Complete || !strings.Contains(f.Detail, "due by 2027-01-06") {
		t.Fatalf("an un-uploaded 2027 encounter: %+v", f)
	}
	overdue := findingFor(t, Validate(rules, member, []Service{serviceOn("2027-01-01", pcuDone())}, MustParseDate("2027-01-08")), "ehrUploaded")
	if overdue.Satisfied || !strings.Contains(overdue.Detail, "limit was 2027-01-06") {
		t.Fatalf("an overdue upload: %+v", overdue)
	}

	upload := func(on string) Finding {
		checks := pcuDone()
		checks["ehrUploaded"] = on
		return findingFor(t, Validate(rules, member, []Service{serviceOn("2027-01-01", checks)}, MustParseDate("2027-01-20")), "ehrUploaded")
	}
	if f := upload("2027-01-06"); !f.Satisfied || f.Warning != "" {
		t.Fatalf("an upload on the fifth day: %+v", f)
	}
	// A day late is not refused: it goes to the next payment cycle, so it is
	// a warning on a satisfied finding and does not block.
	late := upload("2027-01-07")
	if !late.Satisfied || !strings.Contains(late.Warning, "1 day after the limit of 2027-01-06") {
		t.Fatalf("an upload on the sixth day: %+v", late)
	}
	if f := upload("2026-12-31"); f.Satisfied {
		t.Fatal("an upload dated before the encounter was accepted")
	}
	if f := upload("2027-01-21"); f.Satisfied {
		t.Fatal("an upload dated after the day asked about was accepted")
	}
}

func TestALateUploadIsCountedAsAWarningNotAGap(t *testing.T) {
	member := completeMember()
	member.Answers["yakapEmpanelment"] = "2027-01-02"
	checks := pcuDone()
	checks["ehrUploaded"] = "2027-01-20"
	report := Validate(shippedRules(t), member, []Service{serviceOn("2027-01-02", checks)}, MustParseDate("2027-01-25"))
	if !report.Complete || report.Counts.Warnings != 1 {
		t.Fatalf("complete = %v, warnings = %d; want complete with one warning", report.Complete, report.Counts.Warnings)
	}
}

// A service saved before this release has no checks at all. It still loads,
// and a claim made from encounters before every dated rule keeps its verdict.
func TestAServiceSavedBeforeTheseRulesStillReadsTheSame(t *testing.T) {
	var s Service
	raw := `{"memberRef":"M0001","date":"2025-06-02","category":"consultation","code":"","description":"Consultation","quantity":1,"amountCentavos":25000,"notes":""}`
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatalf("an old service entry no longer reads: %v", err)
	}
	member := completeMember()
	member.RegisteredOn = MustParseDate("2025-01-02")
	report := Validate(shippedRules(t), member, []Service{s}, MustParseDate("2025-06-30"))
	if !report.Complete || report.Total != 25000 {
		t.Fatalf("an old claim changed: complete = %v, total = %d", report.Complete, report.Total)
	}
	out, _ := json.Marshal(s)
	if strings.Contains(string(out), "checks") {
		t.Fatal("re-encoding an old service entry added a field to it")
	}
}

func TestLoadRulesRefusesBadDatedFields(t *testing.T) {
	base := func() *Rules {
		return &Rules{Version: "t", Notice: "n", Requirements: []Requirement{{
			ID: "a", Label: "A", Kind: KindEncounterDate, Severity: SeverityBlocking, Status: StatusUnverified,
		}}}
	}
	for name, breakIt := range map[string]func(*Rules){
		"from not a date":          func(r *Rules) { r.Requirements[0].From = "1 Jan 2027" },
		"negative withinDays":      func(r *Rules) { r.Requirements[0].WithinDays = -1 },
		"withinDays on other kind": func(r *Rules) { r.Requirements[0].Kind = KindPresent; r.Requirements[0].WithinDays = 5 },
		"renewalFrom on other kind": func(r *Rules) {
			r.Requirements[0].RenewalFrom = "10-01"
		},
		"renewalFrom 29 February": func(r *Rules) {
			r.Requirements[0].Kind = KindDateInEncounterYear
			r.Requirements[0].RenewalFrom = "02-29"
		},
		"encounter check reading a member field": func(r *Rules) { r.Requirements[0].Field = "pin" },
	} {
		r := base()
		breakIt(r)
		if err := r.Check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := base().Check(); err != nil {
		t.Fatalf("the base set is refused: %v", err)
	}
}

func TestBehindNamesWhatAnOlderCopyLacks(t *testing.T) {
	shipped := shippedRules(t)
	old := *shipped
	old.Requirements = nil
	for _, r := range shipped.Requirements {
		switch r.ID {
		case "firstEncounterDate", "yakapEmpanelment", "pcuLiveness", "ehrUploaded":
			continue
		}
		old.Requirements = append(old.Requirements, r)
	}
	behind := old.Behind(shipped)
	if len(behind) != 4 {
		t.Fatalf("behind = %d requirements, want 4", len(behind))
	}
	merged, err := old.WithAdded(behind)
	if err != nil {
		t.Fatal(err)
	}
	if len(merged.Behind(shipped)) != 0 || len(old.Requirements) != len(shipped.Requirements)-4 {
		t.Fatal("adding did not close the gap, or changed the original")
	}
}
