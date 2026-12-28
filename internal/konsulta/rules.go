package konsulta

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// defaultRulesJSON is the one data file in this repository that says what a
// claim has to contain. It is deliberately the only place such a statement is
// made: no validation rule, no required field and no package content is
// hard-coded anywhere else in the tool.
//
//go:embed rules.json
var defaultRulesJSON []byte

// Requirement statuses. There are two, and the difference is the whole point of
// the file: either a named instrument is quoted against the requirement, or the
// requirement is this tool's assumption and says so everywhere it appears.
const (
	StatusCited      = "cited"
	StatusUnverified = "unverified"
)

// Requirement severities. A blocking requirement can make a claim incomplete; an
// advisory one is reported and never blocks.
const (
	SeverityBlocking = "blocking"
	SeverityAdvisory = "advisory"
)

// Requirement kinds — the checks this tool knows how to make.
const (
	KindPresent       = "present"         // a value was recorded
	KindOneOf         = "one_of"          // the value is one of a listed set
	KindDigits        = "digits"          // the value holds exactly N digits
	KindDateNotFuture = "date_not_future" // a real date, not after the day asked about
	KindServiceIn     = "service_in"      // the claim holds a service in one of these categories
	// A member date that has to fall in the calendar year of the latest
	// encounter it covers: a document valid for one calendar year.
	KindDateInEncounterYear = "date_in_encounter_year"
	// Checked on every rendered service (encounter) rather than on the member:
	// the answer is held on the service entry, keyed by the requirement id.
	KindEncounterOneOf = "encounter_one_of" // every encounter has one of the listed answers
	KindEncounterDate  = "encounter_date"   // every encounter has a date recorded, not before it, and on time if WithinDays is set
)

// Requirement is one line of the requirement set.
type Requirement struct {
	ID    string `json:"id"`
	Field string `json:"field"` // a member field; empty means a profiling answer keyed by ID
	Group string `json:"group"`
	Label string `json:"label"`
	Kind  string `json:"kind"`

	Digits     int      `json:"digits,omitempty"`
	Options    []string `json:"options,omitempty"`
	Categories []string `json:"categories,omitempty"`
	MinAge     int      `json:"minAge,omitempty"`
	MaxAge     int      `json:"maxAge,omitempty"`
	// From is the first encounter date (YYYY-MM-DD) this requirement applies
	// to; empty means always. An encounter dated before it is judged without
	// it, because the rule did not exist yet.
	From string `json:"from,omitempty"`
	// WithinDays is a deadline in calendar days after the encounter, for an
	// encounter_date requirement. A date recorded later is a warning, not a
	// gap: the thing was done, late.
	WithinDays int `json:"withinDays,omitempty"`
	// RenewalFrom ("MM-DD"), for a date_in_encounter_year check: a renewal
	// signed on or after this day of the previous year also counts.
	RenewalFrom string `json:"renewalFrom,omitempty"`

	Severity string `json:"severity"`
	Status   string `json:"status"`
	Source   string `json:"source,omitempty"`
	// Sensitive marks a value that must never appear in a message, a log line
	// or a file name. A finding about a sensitive value says what is wrong
	// with it and never repeats it.
	Sensitive bool   `json:"sensitive,omitempty"`
	Help      string `json:"help,omitempty"`
}

// Cited reports whether a named instrument is quoted against the requirement.
func (r Requirement) Cited() bool {
	return r.Status == StatusCited && strings.TrimSpace(r.Source) != ""
}

// PerEncounter reports whether the requirement is checked on each rendered
// service rather than on the member record.
func (r Requirement) PerEncounter() bool {
	return r.Kind == KindEncounterOneOf || r.Kind == KindEncounterDate
}

// FromDate is the first encounter date the requirement applies to; zero means
// always. Check refuses a From that does not parse, so the error is ignored.
func (r Requirement) FromDate() Date {
	if r.From == "" {
		return Date{}
	}
	d, _ := ParseDate(r.From)
	return d
}

// Blocking reports whether failing this requirement makes a claim incomplete.
func (r Requirement) Blocking() bool { return r.Severity == SeverityBlocking }

// AppliesAtAge reports whether an age-bounded requirement applies to a member of
// this age. A bound of nought is no bound.
func (r Requirement) AppliesAtAge(age int) bool {
	if r.MinAge > 0 && age < r.MinAge {
		return false
	}
	if r.MaxAge > 0 && age > r.MaxAge {
		return false
	}
	return true
}

// ServiceCategory is one of the kinds of thing a clinic can record as rendered.
// The list is in the same editable file and carries the same status, because
// what the YAKAP (formerly Konsulta) package covers is PhilHealth's to say.
type ServiceCategory struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
}

// Rules is the whole requirement set, as loaded.
type Rules struct {
	Version string `json:"version"`
	// Notice is shown wherever a verdict from this rule set is shown. A rule
	// set with no notice is refused, so a clinic that edits this file cannot
	// end up with a tool that presents its assumptions as settled fact.
	Notice            string            `json:"notice"`
	ReviewedOn        string            `json:"reviewedOn"`
	ReviewedBy        string            `json:"reviewedBy"`
	ServiceCategories []ServiceCategory `json:"serviceCategories"`
	Requirements      []Requirement     `json:"requirements"`

	// keptSources is set on a subset, so that a verdict from it still names
	// every instrument the whole set rests on.
	keptSources []string
}

// DefaultRules is the requirement set shipped with the tool.
func DefaultRules() (*Rules, error) { return LoadRules(defaultRulesJSON) }

// LoadRules reads a requirement set and checks it is usable. A clinic is meant
// to edit this file, so everything that could be mistyped in it is caught here
// rather than producing a quietly wrong verdict later: an unknown kind, a
// one_of with no options, a digit count of nought, a category that is not in
// the category list, a duplicate id, a "cited" requirement with nothing quoted.
func LoadRules(raw []byte) (*Rules, error) {
	var rules Rules
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&rules); err != nil {
		return nil, fmt.Errorf("the requirement set is not valid JSON: %w", err)
	}
	if err := rules.Check(); err != nil {
		return nil, err
	}
	return &rules, nil
}

// Check validates the requirement set itself.
func (rules *Rules) Check() error {
	if strings.TrimSpace(rules.Notice) == "" {
		return fmt.Errorf("the requirement set has no notice; it must carry the sentence that tells its reader to verify it against the current PhilHealth YAKAP circulars")
	}
	if len(rules.Requirements) == 0 {
		return fmt.Errorf("the requirement set has no requirements in it")
	}

	categories := map[string]bool{}
	for _, c := range rules.ServiceCategories {
		if strings.TrimSpace(c.ID) == "" {
			return fmt.Errorf("a service category has no id")
		}
		if categories[c.ID] {
			return fmt.Errorf("service category %q appears twice", c.ID)
		}
		categories[c.ID] = true
	}

	seen := map[string]bool{}
	for i, r := range rules.Requirements {
		where := fmt.Sprintf("requirement %d", i+1)
		if strings.TrimSpace(r.ID) == "" {
			return fmt.Errorf("%s has no id", where)
		}
		where = fmt.Sprintf("requirement %q", r.ID)
		if seen[r.ID] {
			return fmt.Errorf("%s appears twice", where)
		}
		seen[r.ID] = true

		if strings.TrimSpace(r.Label) == "" {
			return fmt.Errorf("%s has no label; a verdict has to be able to name what it failed", where)
		}
		switch r.Severity {
		case SeverityBlocking, SeverityAdvisory:
		default:
			return fmt.Errorf("%s has severity %q; it must be %q or %q", where, r.Severity, SeverityBlocking, SeverityAdvisory)
		}
		switch r.Status {
		case StatusCited:
			if strings.TrimSpace(r.Source) == "" {
				return fmt.Errorf("%s is marked %q but quotes no instrument; either name the instrument or mark it %q", where, StatusCited, StatusUnverified)
			}
		case StatusUnverified:
		default:
			return fmt.Errorf("%s has status %q; it must be %q or %q", where, r.Status, StatusCited, StatusUnverified)
		}
		if r.Field != "" {
			known := false
			for _, f := range KnownFields {
				if f == r.Field {
					known = true
					break
				}
			}
			if !known {
				return fmt.Errorf("%s reads member field %q, which this tool does not hold; leave field empty for a profiling answer, or use one of: %s",
					where, r.Field, strings.Join(KnownFields, ", "))
			}
		}
		if r.From != "" {
			if _, err := ParseDate(r.From); err != nil {
				return fmt.Errorf("%s has from %q, which is not a date in YYYY-MM-DD form", where, r.From)
			}
		}
		if r.RenewalFrom != "" {
			if r.Kind != KindDateInEncounterYear {
				return fmt.Errorf("%s sets renewalFrom, which only a %q check uses", where, KindDateInEncounterYear)
			}
			// A non-leap year, so 02-29 is refused rather than failing later.
			if _, err := ParseDate("2001-" + r.RenewalFrom); err != nil {
				return fmt.Errorf("%s has renewalFrom %q, which is not a day in MM-DD form", where, r.RenewalFrom)
			}
		}
		if r.WithinDays < 0 {
			return fmt.Errorf("%s has a negative withinDays", where)
		}
		if r.WithinDays > 0 && r.Kind != KindEncounterDate {
			return fmt.Errorf("%s sets withinDays, which only an %q check uses", where, KindEncounterDate)
		}
		if r.PerEncounter() && r.Field != "" {
			return fmt.Errorf("%s is checked on each encounter, so it cannot read member field %q", where, r.Field)
		}
		if r.MinAge < 0 || r.MaxAge < 0 {
			return fmt.Errorf("%s has a negative age bound", where)
		}
		if r.MaxAge > 0 && r.MinAge > r.MaxAge {
			return fmt.Errorf("%s applies from age %d to age %d, which is nobody", where, r.MinAge, r.MaxAge)
		}

		switch r.Kind {
		case KindPresent, KindDateNotFuture, KindDateInEncounterYear, KindEncounterDate:
		case KindOneOf, KindEncounterOneOf:
			if len(r.Options) == 0 {
				return fmt.Errorf("%s is a %q check with no options listed", where, KindOneOf)
			}
		case KindDigits:
			if r.Digits <= 0 {
				return fmt.Errorf("%s is a %q check with a digit count of %d", where, KindDigits, r.Digits)
			}
		case KindServiceIn:
			if len(r.Categories) == 0 {
				return fmt.Errorf("%s is a %q check with no categories listed", where, KindServiceIn)
			}
			for _, c := range r.Categories {
				if !categories[c] {
					return fmt.Errorf("%s wants a service in category %q, which is not in serviceCategories", where, c)
				}
			}
		default:
			return fmt.Errorf("%s has kind %q, which this tool does not know how to check", where, r.Kind)
		}
	}
	return nil
}

// Find returns a requirement by id.
func (rules *Rules) Find(id string) (Requirement, bool) {
	for _, r := range rules.Requirements {
		if r.ID == id {
			return r, true
		}
	}
	return Requirement{}, false
}

// Category returns a service category by id.
func (rules *Rules) Category(id string) (ServiceCategory, bool) {
	for _, c := range rules.ServiceCategories {
		if c.ID == id {
			return c, true
		}
	}
	return ServiceCategory{}, false
}

// WithoutServiceChecks is the requirement set with the requirements about what
// was rendered taken out — the service_in checks and the ones made on each
// encounter: the set that applies to a member's own record, before any claim
// exists. Everything else is carried over — the notice, the version,
// the sources — so a verdict from the subset still arrives with the standing of
// the set it came from.
func (rules *Rules) WithoutServiceChecks() *Rules {
	out := *rules
	out.keptSources = rules.Sources()
	out.Requirements = nil
	for _, r := range rules.Requirements {
		if r.Kind == KindServiceIn || r.PerEncounter() {
			continue
		}
		out.Requirements = append(out.Requirements, r)
	}
	return &out
}

// Groups lists the requirement groups in the order they first appear, which is
// the order the interface draws the form in.
func (rules *Rules) Groups() []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range rules.Requirements {
		if r.Group == "" || seen[r.Group] {
			continue
		}
		seen[r.Group] = true
		out = append(out, r.Group)
	}
	return out
}

// Counts summarises the requirement set: how much of it is sourced and how much
// of it is this tool's own assumption. The interface shows this figure beside
// every verdict, because "fourteen of the nineteen blocking requirements behind
// this answer are unverified" is the single most useful thing a clinic can know
// about it.
type Counts struct {
	Total              int `json:"total"`
	Cited              int `json:"cited"`
	Unverified         int `json:"unverified"`
	Blocking           int `json:"blocking"`
	BlockingUnverified int `json:"blockingUnverified"`
}

// Summarise counts the requirement set.
func (rules *Rules) Summarise() Counts {
	var out Counts
	for _, r := range rules.Requirements {
		out.Total++
		if r.Cited() {
			out.Cited++
		} else {
			out.Unverified++
		}
		if r.Blocking() {
			out.Blocking++
			if !r.Cited() {
				out.BlockingUnverified++
			}
		}
	}
	return out
}

// Sources lists the distinct instruments quoted anywhere in the requirement
// set, so the interface and the export can show what the rule set does rest on.
func (rules *Rules) Sources() []string {
	if rules.keptSources != nil {
		return append([]string{}, rules.keptSources...)
	}
	seen := map[string]bool{}
	var out []string
	for _, r := range rules.Requirements {
		if !r.Cited() || seen[r.Source] {
			continue
		}
		seen[r.Source] = true
		out = append(out, r.Source)
	}
	sort.Strings(out)
	return out
}

// Behind lists the requirements of the shipped set that this set does not
// carry, matched by id. A clinic that runs its own copy of an older release's
// file keeps its own verdicts; this is how the tool tells it what that copy is
// missing, rather than changing the file behind its back.
func (rules *Rules) Behind(shipped *Rules) []Requirement {
	have := map[string]bool{}
	for _, r := range rules.Requirements {
		have[r.ID] = true
	}
	out := []Requirement{}
	for _, r := range shipped.Requirements {
		if !have[r.ID] {
			out = append(out, r)
		}
	}
	return out
}

// WithAdded is a copy of the set with the given requirements appended, checked
// as a whole. Nothing already in the set is changed.
func (rules *Rules) WithAdded(add []Requirement) (*Rules, error) {
	out := *rules
	out.Requirements = append(append([]Requirement{}, rules.Requirements...), add...)
	if err := out.Check(); err != nil {
		return nil, err
	}
	return &out, nil
}
