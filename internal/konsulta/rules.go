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

// Requirement kinds — the five checks this tool knows how to make.
const (
	KindPresent       = "present"         // a value was recorded
	KindOneOf         = "one_of"          // the value is one of a listed set
	KindDigits        = "digits"          // the value holds exactly N digits
	KindDateNotFuture = "date_not_future" // a real date, not after the day asked about
	KindServiceIn     = "service_in"      // the claim holds a service in one of these categories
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
// what the Konsulta package actually covers is PhilHealth's to say.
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
		return fmt.Errorf("the requirement set has no notice; it must carry the sentence that tells its reader to verify it against the current PhilHealth Konsulta circular")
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
		if r.MinAge < 0 || r.MaxAge < 0 {
			return fmt.Errorf("%s has a negative age bound", where)
		}
		if r.MaxAge > 0 && r.MinAge > r.MaxAge {
			return fmt.Errorf("%s applies from age %d to age %d, which is nobody", where, r.MinAge, r.MaxAge)
		}

		switch r.Kind {
		case KindPresent, KindDateNotFuture:
		case KindOneOf:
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
// was rendered taken out: the set that applies to a member's own record, before
// any claim exists. Everything else is carried over — the notice, the version,
// the sources — so a verdict from the subset still arrives with the standing of
// the set it came from.
func (rules *Rules) WithoutServiceChecks() *Rules {
	out := *rules
	out.Requirements = nil
	for _, r := range rules.Requirements {
		if r.Kind == KindServiceIn {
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
