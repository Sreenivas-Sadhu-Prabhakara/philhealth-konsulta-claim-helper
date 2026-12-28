package konsulta

import (
	"strings"
	"testing"
)

// theAsOfDay is the day every test in this file asks about, so that ages and
// "not in the future" checks are fixed rather than drifting with the clock.
const theAsOfDay = "2026-03-04"

// completeMember is a member record that satisfies every blocking requirement
// in the shipped requirement set. It is written out field by field on purpose:
// if a blocking requirement is added to rules.json and nobody fills it in here,
// TestACompleteClaimIsComplete fails, which is exactly the right outcome.
func completeMember() Member {
	return Member{
		PIN:                "01-234567890-1",
		FamilyName:         "de la Cruz",
		GivenName:          "María Josefa",
		MiddleName:         "Reyes",
		Suffix:             "",
		Sex:                "Female",
		BirthDate:          MustParseDate("1979-06-14"),
		RegisteredOn:       MustParseDate("2026-01-08"),
		MembershipCategory: "Indirect contributor, per her MDR",
		Contact:            "0917 555 0101",
		Address:            "12 Sampaguita St, Barangay Malusak, Santa Rosa, Laguna",
		PrivacyConsent:     "recorded",
		Answers: map[string]string{
			"attendingProvider":  "Dr A. Mendoza, PRC 0123456",
			"heightCm":           "154",
			"weightKg":           "61.5",
			"bpSystolic":         "138",
			"bpDiastolic":        "86",
			"pastMedicalHistory": "Type 2 diabetes, diagnosed 2021",
			"familyHistory":      "Mother: hypertension",
			"socialHistory":      "Non-smoker; no alcohol; walks to market daily",
			"allergies":          "None reported",
			"riskAssessment":     "done",
			"firstEncounterDate": "2026-01-08",
			"yakapEmpanelment":   "2026-01-08",
		},
	}
}

func completeServices() []Service {
	return []Service{
		{
			MemberRef: "M0001", Date: MustParseDate("2026-03-04"), Category: "consultation",
			Description: "Follow-up consultation", Quantity: 1, Amount: 0,
			Checks: map[string]string{"pcuLiveness": "PCU liveness check done"},
		},
		{
			MemberRef: "M0001", Date: MustParseDate("2026-03-04"), Category: "screening",
			Description: "Blood pressure and blood sugar screening", Quantity: 1, Amount: 0,
			Checks: map[string]string{"pcuLiveness": "PCU liveness check done"},
		},
	}
}

func findingFor(t *testing.T, report Report, id string) Finding {
	t.Helper()
	for _, f := range report.Findings {
		if f.RequirementID == id {
			return f
		}
	}
	t.Fatalf("the report has no finding for requirement %q", id)
	return Finding{}
}

func shippedRules(t *testing.T) *Rules {
	t.Helper()
	rules, err := DefaultRules()
	if err != nil {
		t.Fatalf("the shipped requirement set does not load: %v", err)
	}
	return rules
}

func TestACompleteClaimIsComplete(t *testing.T) {
	rules := shippedRules(t)
	report := Validate(rules, completeMember(), completeServices(), MustParseDate(theAsOfDay))

	if !report.Complete {
		for _, f := range report.Findings {
			if !f.Satisfied && f.Severity == SeverityBlocking {
				t.Errorf("blocking requirement %q failed: %s", f.Requirement, f.Detail)
			}
		}
		t.Fatal("a record filled in against every blocking requirement was reported incomplete")
	}
	if report.Counts.BlockingFailed != 0 {
		t.Fatalf("complete, but %d blocking requirements failed", report.Counts.BlockingFailed)
	}
	// A complete verdict still has to say how much of the rule set behind it
	// is unsourced, or it reads as approval.
	if report.Counts.BlockingUnverified == 0 {
		t.Fatal("the report claims every blocking requirement behind it is sourced, which is not true of this rule set")
	}
	if strings.TrimSpace(report.Notice) == "" {
		t.Fatal("the report carries no notice about the standing of its rule set")
	}
}

func TestIncompleteVerdictsNameTheRequirementAndItsSource(t *testing.T) {
	rules := shippedRules(t)
	asOf := MustParseDate(theAsOfDay)

	cases := []struct {
		name string
		// change the record, and say which requirement must then fail
		change         func(m *Member, s *[]Service)
		failing        string
		wantComplete   bool
		wantStatus     string
		wantSourceHas  string
		wantDetailHas  string
		wantDetailNots []string
	}{
		{
			name:          "a required profiling field that nobody filled in",
			change:        func(m *Member, _ *[]Service) { delete(m.Answers, "heightCm") },
			failing:       "heightCm",
			wantComplete:  false,
			wantStatus:    StatusUnverified,
			wantDetailHas: "nothing is recorded",
		},
		{
			name:          "a requirement that does quote an instrument",
			change:        func(m *Member, _ *[]Service) { m.PrivacyConsent = "not recorded" },
			failing:       "privacyConsent",
			wantComplete:  false,
			wantStatus:    StatusCited,
			wantSourceHas: "Republic Act No. 10173",
			wantDetailHas: "not one of",
		},
		{
			name:           "a PIN of the wrong length, reported without repeating it",
			change:         func(m *Member, _ *[]Service) { m.PIN = "01-2345-6" },
			failing:        "pin",
			wantComplete:   false,
			wantStatus:     StatusUnverified,
			wantDetailHas:  "7 digits",
			wantDetailNots: []string{"2345", "01-2345-6"},
		},
		{
			name:          "a value outside the listed options",
			change:        func(m *Member, _ *[]Service) { m.Sex = "F" },
			failing:       "sex",
			wantComplete:  false,
			wantStatus:    StatusUnverified,
			wantDetailHas: "not one of",
		},
		{
			name:          "a registration date in the future",
			change:        func(m *Member, _ *[]Service) { m.RegisteredOn = MustParseDate("2026-04-01") },
			failing:       "registeredOn",
			wantComplete:  false,
			wantStatus:    StatusUnverified,
			wantDetailHas: "after 2026-03-04",
		},
		{
			name:          "a claim with nothing rendered in it",
			change:        func(_ *Member, s *[]Service) { *s = nil },
			failing:       "consultationService",
			wantComplete:  false,
			wantStatus:    StatusUnverified,
			wantDetailHas: "no rendered services",
		},
		{
			name: "services, but none of them a consultation",
			change: func(_ *Member, s *[]Service) {
				*s = []Service{{MemberRef: "M0001", Date: MustParseDate("2026-03-04"),
					Category: "laboratory", Description: "Fasting blood sugar", Quantity: 1}}
			},
			failing:       "consultationService",
			wantComplete:  false,
			wantStatus:    StatusUnverified,
			wantDetailHas: "none of the 1 services",
		},
		{
			name:          "a missing middle name is advisory and does not block",
			change:        func(m *Member, _ *[]Service) { m.MiddleName = "" },
			failing:       "middleName",
			wantComplete:  true,
			wantStatus:    StatusUnverified,
			wantDetailHas: "nothing is recorded",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			member := completeMember()
			services := completeServices()
			c.change(&member, &services)

			report := Validate(rules, member, services, asOf)
			if report.Complete != c.wantComplete {
				t.Fatalf("complete = %v, want %v", report.Complete, c.wantComplete)
			}

			f := findingFor(t, report, c.failing)
			if f.Satisfied {
				t.Fatalf("requirement %q passed; it should have failed", c.failing)
			}
			// The whole point: a failure is never a bare cross.
			if strings.TrimSpace(f.Requirement) == "" {
				t.Fatal("the finding does not name the requirement it failed")
			}
			if strings.TrimSpace(f.Detail) == "" {
				t.Fatal("the finding does not say what failed")
			}
			if f.Status != c.wantStatus {
				t.Fatalf("status = %q, want %q", f.Status, c.wantStatus)
			}
			if c.wantStatus == StatusCited {
				if !strings.Contains(f.Source, c.wantSourceHas) {
					t.Fatalf("source = %q, want it to quote %q", f.Source, c.wantSourceHas)
				}
				if f.Unverified() {
					t.Fatal("a finding with an instrument quoted against it reports itself unverified")
				}
			} else {
				if !f.Unverified() {
					t.Fatal("a finding this tool could not source does not report itself unverified")
				}
				if strings.TrimSpace(f.Source) != "" {
					t.Fatalf("an unverified requirement quotes %q; it must quote nothing", f.Source)
				}
				if strings.TrimSpace(f.Help) == "" {
					t.Fatal("an unverified requirement must at least explain where it came from")
				}
			}
			if !strings.Contains(f.Detail, c.wantDetailHas) {
				t.Fatalf("detail = %q, want it to contain %q", f.Detail, c.wantDetailHas)
			}
			for _, never := range c.wantDetailNots {
				if strings.Contains(f.Detail, never) {
					t.Fatalf("detail = %q; it repeats %q, which is sensitive", f.Detail, never)
				}
			}
		})
	}
}

func TestAgeBoundedRequirementsAreSkippedAndSaySo(t *testing.T) {
	rules := shippedRules(t)
	member := completeMember()
	member.BirthDate = MustParseDate("2021-05-02") // four years old on the as-of day
	delete(member.Answers, "bpSystolic")
	delete(member.Answers, "bpDiastolic")

	report := Validate(rules, member, completeServices(), MustParseDate(theAsOfDay))
	if !report.Complete {
		t.Fatal("a four-year-old with no blood pressure recorded was reported incomplete")
	}
	f := findingFor(t, report, "bpSystolic")
	if f.Applicable {
		t.Fatal("the blood pressure requirement reports itself as applying to a four-year-old")
	}
	if !strings.Contains(f.Detail, "does not apply") || !strings.Contains(f.Detail, "from age 20") {
		t.Fatalf("a skipped requirement must say why it was skipped; detail = %q", f.Detail)
	}
	if report.Counts.NotApplicable < 2 {
		t.Fatalf("notApplicable = %d, want at least the two blood pressure requirements", report.Counts.NotApplicable)
	}
}

// A requirement marked unverified behaves exactly like any other requirement —
// it can fail a claim — but the report says, in the finding itself, that the
// requirement is this tool's assumption and not a sourced rule.
func TestAnUnverifiedRequirementBlocksButIsLabelledUnverified(t *testing.T) {
	rules := &Rules{
		Version: "test",
		Notice:  "A test requirement set. Verify against the current PhilHealth Konsulta circular.",
		Requirements: []Requirement{
			{
				ID: "somethingWeCouldNotSource", Group: "Test", Label: "A field we think is required",
				Kind: KindPresent, Severity: SeverityBlocking, Status: StatusUnverified,
				Help: "We could not source this; it is our reading of the package.",
			},
			{
				ID: "privacyConsent", Field: "privacyConsent", Group: "Test", Label: "Consent recorded",
				Kind: KindOneOf, Options: []string{"recorded"},
				Severity: SeverityBlocking, Status: StatusCited,
				Source: "Republic Act No. 10173 (Data Privacy Act of 2012)",
			},
		},
	}
	if err := rules.Check(); err != nil {
		t.Fatalf("the test requirement set is itself malformed: %v", err)
	}

	report := Validate(rules, completeMember(), completeServices(), MustParseDate(theAsOfDay))
	if report.Complete {
		t.Fatal("a blocking unverified requirement that failed did not make the claim incomplete")
	}
	if report.Counts.BlockingFailed != 1 || report.Counts.FailedUnverified != 1 {
		t.Fatalf("counts = %+v, want exactly one blocking failure and one unverified failure", report.Counts)
	}
	if report.Counts.BlockingUnverified != 1 {
		t.Fatalf("blockingUnverified = %d, want 1 of the 2 blocking requirements", report.Counts.BlockingUnverified)
	}

	f := findingFor(t, report, "somethingWeCouldNotSource")
	if !f.Unverified() || f.Status != StatusUnverified {
		t.Fatal("the finding does not declare itself unverified")
	}
	if f.Source != "" {
		t.Fatalf("an unverified finding quotes %q", f.Source)
	}
	if !strings.Contains(f.Detail, "nothing is recorded") {
		t.Fatalf("detail = %q", f.Detail)
	}

	// The cited one is satisfied here, and still carries its instrument, so a
	// reader can see which of the two the verdict actually rests on.
	cited := findingFor(t, report, "privacyConsent")
	if !cited.Satisfied || cited.Unverified() {
		t.Fatalf("the cited requirement reads as %+v", cited)
	}
}

// Whatever the record, no finding is ever a bare verdict: every one names its
// requirement, says what happened, and carries its standing.
func TestEveryFindingExplainsItself(t *testing.T) {
	rules := shippedRules(t)
	records := []Member{completeMember(), {}, {PIN: "x", Answers: map[string]string{}}}

	for i, member := range records {
		report := Validate(rules, member, nil, MustParseDate(theAsOfDay))
		if len(report.Findings) != len(rules.Requirements) {
			t.Fatalf("record %d produced %d findings for %d requirements", i, len(report.Findings), len(rules.Requirements))
		}
		for _, f := range report.Findings {
			if strings.TrimSpace(f.Requirement) == "" || strings.TrimSpace(f.Detail) == "" {
				t.Fatalf("record %d: a finding with no requirement or no detail: %+v", i, f)
			}
			if f.Status != StatusCited && f.Status != StatusUnverified {
				t.Fatalf("record %d: finding %q has status %q", i, f.RequirementID, f.Status)
			}
			if f.Status == StatusCited && strings.TrimSpace(f.Source) == "" {
				t.Fatalf("record %d: finding %q is cited and quotes nothing", i, f.RequirementID)
			}
		}
	}
}

func TestReportTotalsTheClinicsOwnFigures(t *testing.T) {
	services := completeServices()
	services[0].Amount = 25000 // ₱250.00, as entered by the clinic
	services[1].Amount = 7550  // ₱75.50
	report := Validate(shippedRules(t), completeMember(), services, MustParseDate(theAsOfDay))
	if report.Total != 32550 {
		t.Fatalf("total = %d centavos (%s), want 32550", report.Total, report.Total)
	}
	if report.Total.String() != "325.50" {
		t.Fatalf("total printed as %q", report.Total.String())
	}
}
