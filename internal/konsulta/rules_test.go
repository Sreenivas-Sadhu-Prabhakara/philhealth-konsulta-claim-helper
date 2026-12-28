package konsulta

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestShippedRequirementSetLoadsAndDisclosesItself(t *testing.T) {
	rules, err := DefaultRules()
	if err != nil {
		t.Fatalf("the shipped requirement set does not load: %v", err)
	}

	notice := strings.ToLower(rules.Notice)
	for _, phrase := range []string{"working interpretation", "yakap", "2026-0025", "1 january 2027"} {
		if !strings.Contains(notice, phrase) {
			t.Fatalf("the notice does not say %q; it is the one thing a reader has to be told", phrase)
		}
	}

	counts := rules.Summarise()
	if counts.Total != len(rules.Requirements) {
		t.Fatalf("counted %d of %d requirements", counts.Total, len(rules.Requirements))
	}
	if counts.Cited+counts.Unverified != counts.Total {
		t.Fatalf("counts do not add up: %+v", counts)
	}
	if counts.Cited == 0 {
		t.Fatal("nothing in the shipped set quotes an instrument")
	}
	if counts.Unverified == 0 {
		t.Fatal("the shipped set claims every one of its requirements is sourced, which is not true")
	}

	// Everything the set does quote has to be a real instrument named in full.
	for _, source := range rules.Sources() {
		if !strings.Contains(source, "Republic Act No.") && !strings.Contains(source, "PhilHealth Circular No. 20") {
			t.Fatalf("source %q is not an instrument named by number", source)
		}
	}

	if len(rules.Groups()) < 2 {
		t.Fatalf("the set has %d groups; the interface draws the form from them", len(rules.Groups()))
	}
}

// Nothing outside rules.json may assert what a claim has to contain. This is a
// blunt check, and it is the one that stops a required field creeping into Go
// code where no clinic would ever find it to change.
func TestNoRequirementIsHardCodedOutsideTheRuleFile(t *testing.T) {
	rules, err := DefaultRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules.Requirements {
		if r.Kind == KindOneOf && len(r.Options) == 0 {
			t.Fatalf("requirement %q lists no options, so the options must be coming from somewhere else", r.ID)
		}
		if r.Kind == KindDigits && r.Digits == 0 {
			t.Fatalf("requirement %q counts no digits, so the count must be coming from somewhere else", r.ID)
		}
	}
}

func TestLoadRulesRefusesAMalformedSet(t *testing.T) {
	good := Rules{
		Version: "test",
		Notice:  "A test set. Verify against the current PhilHealth Konsulta circular.",
		ServiceCategories: []ServiceCategory{
			{ID: "consultation", Label: "Consultation", Status: StatusUnverified},
		},
		Requirements: []Requirement{
			{ID: "a", Label: "A", Kind: KindPresent, Severity: SeverityBlocking, Status: StatusUnverified},
		},
	}

	cases := []struct {
		name    string
		break_  func(r *Rules)
		wantHas string
	}{
		{
			name:    "no notice",
			break_:  func(r *Rules) { r.Notice = "" },
			wantHas: "verify it against the current PhilHealth YAKAP circulars",
		},
		{
			name:    "no requirements",
			break_:  func(r *Rules) { r.Requirements = nil },
			wantHas: "no requirements",
		},
		{
			name:    "a requirement with no id",
			break_:  func(r *Rules) { r.Requirements[0].ID = "" },
			wantHas: "has no id",
		},
		{
			name: "the same id twice",
			break_: func(r *Rules) {
				r.Requirements = append(r.Requirements, r.Requirements[0])
			},
			wantHas: "appears twice",
		},
		{
			name:    "a requirement with no label",
			break_:  func(r *Rules) { r.Requirements[0].Label = "" },
			wantHas: "has no label",
		},
		{
			name:    "a kind this tool cannot check",
			break_:  func(r *Rules) { r.Requirements[0].Kind = "looks_about_right" },
			wantHas: "does not know how to check",
		},
		{
			name:    "a one_of with no options",
			break_:  func(r *Rules) { r.Requirements[0].Kind = KindOneOf },
			wantHas: "no options listed",
		},
		{
			name: "a digit count of nothing",
			break_: func(r *Rules) {
				r.Requirements[0].Kind = KindDigits
				r.Requirements[0].Digits = 0
			},
			wantHas: "digit count",
		},
		{
			name: "a service check naming a category that is not listed",
			break_: func(r *Rules) {
				r.Requirements[0].Kind = KindServiceIn
				r.Requirements[0].Categories = []string{"accupuncture"}
			},
			wantHas: "not in serviceCategories",
		},
		{
			name:    "cited, but quoting nothing",
			break_:  func(r *Rules) { r.Requirements[0].Status = StatusCited },
			wantHas: "quotes no instrument",
		},
		{
			name:    "a status that is neither",
			break_:  func(r *Rules) { r.Requirements[0].Status = "probably fine" },
			wantHas: "it must be",
		},
		{
			name:    "a severity that is neither",
			break_:  func(r *Rules) { r.Requirements[0].Severity = "quite important" },
			wantHas: "it must be",
		},
		{
			name:    "a member field this tool does not hold",
			break_:  func(r *Rules) { r.Requirements[0].Field = "mothersMaidenName" },
			wantHas: "does not hold",
		},
		{
			name: "an age band that is nobody",
			break_: func(r *Rules) {
				r.Requirements[0].MinAge = 40
				r.Requirements[0].MaxAge = 20
			},
			wantHas: "which is nobody",
		},
		{
			name: "the same service category twice",
			break_: func(r *Rules) {
				r.ServiceCategories = append(r.ServiceCategories, r.ServiceCategories[0])
			},
			wantHas: "appears twice",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			broken := good
			broken.Requirements = append([]Requirement{}, good.Requirements...)
			broken.ServiceCategories = append([]ServiceCategory{}, good.ServiceCategories...)
			c.break_(&broken)

			raw, err := json.Marshal(broken)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := LoadRules(raw); err == nil {
				t.Fatal("a malformed requirement set was accepted")
			} else if !strings.Contains(err.Error(), c.wantHas) {
				t.Fatalf("error %q does not mention %q", err, c.wantHas)
			}
		})
	}

	// The unbroken one has to load, or the cases above prove nothing.
	raw, err := json.Marshal(good)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRules(raw); err != nil {
		t.Fatalf("the control set did not load: %v", err)
	}
}

func TestLoadRulesRefusesUnknownFieldsInTheFile(t *testing.T) {
	raw := []byte(`{"version":"x","notice":"Verify against the current PhilHealth Konsulta circular.",
	 "requirements":[{"id":"a","label":"A","kind":"present","severity":"blocking","status":"unverified","mandatory":true}]}`)
	if _, err := LoadRules(raw); err == nil {
		t.Fatal("a requirement with a key this tool does not understand was accepted; it would have been silently ignored")
	}
}

func TestWithoutServiceChecksKeepsTheStandingOfTheSet(t *testing.T) {
	rules := shippedRules(t)
	subset := rules.WithoutServiceChecks()

	if len(subset.Requirements) >= len(rules.Requirements) {
		t.Fatal("the subset took nothing out; the shipped set has service requirements in it")
	}
	for _, r := range subset.Requirements {
		if r.Kind == KindServiceIn {
			t.Fatalf("requirement %q is a service check and should not be in the member subset", r.ID)
		}
	}
	if subset.Notice != rules.Notice || subset.Version != rules.Version {
		t.Fatal("a verdict from the subset would arrive without the notice of the set it came from")
	}
	if len(subset.Sources()) != len(rules.Sources()) {
		t.Fatal("the subset lost the instruments the set quotes")
	}
	// The original is untouched: the subset is a view, not an edit.
	if len(rules.Requirements) != len(shippedRules(t).Requirements) {
		t.Fatal("taking the subset changed the set it came from")
	}

	// A member with nothing rendered is complete against the member subset.
	report := Validate(subset, completeMember(), nil, MustParseDate(theAsOfDay))
	if !report.Complete {
		t.Fatalf("a fully profiled member with no visit yet reads as incomplete: %+v", report.Counts)
	}
}
