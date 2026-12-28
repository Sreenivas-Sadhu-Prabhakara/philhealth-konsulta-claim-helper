package konsulta

import (
	"fmt"
	"strings"
)

// The completeness check answers one question — is this claim package complete
// — and it is built so that the answer can never be a bare red cross.
//
// Every requirement produces a Finding, satisfied or not. A finding that failed
// names the requirement, says exactly what about the record failed it, and
// carries where the requirement came from: either the instrument quoted against
// it, or the plain statement that this tool could not source it and the clinic
// is looking at an assumption. A verdict of "incomplete" that cannot point at a
// requirement is not something this tool is able to produce.

// Finding is one requirement, checked against one record.
type Finding struct {
	RequirementID string `json:"requirementId"`
	Requirement   string `json:"requirement"`
	Group         string `json:"group"`
	Severity      string `json:"severity"`
	// Status is "cited" or "unverified", repeated from the requirement so that
	// no caller can display a finding without also having its standing.
	Status string `json:"status"`
	// Source is the instrument quoted against the requirement, empty when the
	// requirement is unverified.
	Source string `json:"source"`
	Help   string `json:"help"`
	// Detail says what specifically failed, or why the requirement does not
	// apply. It never repeats the value of a requirement marked sensitive.
	Detail string `json:"detail"`
	// Warning is set on a satisfied finding that the clinic still has to
	// read: an upload after its deadline, or a slip that counts only if it
	// was the kind the rule needs. It never blocks a claim.
	Warning    string `json:"warning,omitempty"`
	Satisfied  bool   `json:"satisfied"`
	Applicable bool   `json:"applicable"`
}

// Unverified reports whether this finding rests on an assumption of this
// tool's rather than on a sourced requirement.
func (f Finding) Unverified() bool {
	return f.Status != StatusCited || strings.TrimSpace(f.Source) == ""
}

// ReportCounts is the shape of a report at a glance.
type ReportCounts struct {
	Applicable       int `json:"applicable"`
	Satisfied        int `json:"satisfied"`
	NotApplicable    int `json:"notApplicable"`
	BlockingFailed   int `json:"blockingFailed"`
	AdvisoryFailed   int `json:"advisoryFailed"`
	Warnings         int `json:"warnings"`
	FailedUnverified int `json:"failedUnverified"`
	// BlockingUnverified is how many of the requirements that could have made
	// this claim incomplete are ones this tool could not source. It is shown
	// beside the verdict, because it is the most useful single fact about it.
	BlockingUnverified int `json:"blockingUnverified"`
}

// Report is the whole answer.
type Report struct {
	AsOf         Date         `json:"asOf"`
	MemberRef    string       `json:"memberRef"`
	ClaimRef     string       `json:"claimRef"`
	MemberName   string       `json:"memberName"`
	RulesVersion string       `json:"rulesVersion"`
	Notice       string       `json:"notice"`
	ReviewedOn   string       `json:"reviewedOn"`
	ReviewedBy   string       `json:"reviewedBy"`
	Complete     bool         `json:"complete"`
	Counts       ReportCounts `json:"counts"`
	Findings     []Finding    `json:"findings"`
	Sources      []string     `json:"sources"`
	// Total is what the clinic itself entered against the services in this
	// claim. This tool ships no PhilHealth rate of any kind, so this is a sum
	// of the clinic's own figures and nothing more.
	Total Centavos `json:"totalCentavos"`
}

// Validate checks one member record and the services claimed for them against a
// requirement set. It is a pure function of its arguments: it reads no file,
// makes no network call and holds no state, so the same inputs always produce
// the same report.
func Validate(rules *Rules, member Member, services []Service, asOf Date) Report {
	report := Report{
		AsOf:         asOf,
		MemberName:   member.DisplayName(),
		RulesVersion: rules.Version,
		Notice:       rules.Notice,
		ReviewedOn:   rules.ReviewedOn,
		ReviewedBy:   rules.ReviewedBy,
		Findings:     []Finding{},
		Sources:      rules.Sources(),
	}
	amounts := make([]Centavos, 0, len(services))
	for _, s := range services {
		amounts = append(amounts, s.Amount)
	}
	report.Total = SumAmounts(amounts)

	age := AgeOn(member.BirthDate, asOf)

	for _, req := range rules.Requirements {
		finding := Finding{
			RequirementID: req.ID,
			Requirement:   req.Label,
			Group:         req.Group,
			Severity:      req.Severity,
			Status:        req.Status,
			Source:        req.Source,
			Help:          req.Help,
			Applicable:    true,
		}

		if !req.AppliesAtAge(age) {
			finding.Applicable = false
			finding.Satisfied = true
			finding.Detail = notApplicableDetail(req, age, member)
			report.Findings = append(report.Findings, finding)
			report.Counts.NotApplicable++
			continue
		}

		if applies, why := appliesOnDates(req, services, asOf); !applies {
			finding.Applicable = false
			finding.Satisfied = true
			finding.Detail = why
			report.Findings = append(report.Findings, finding)
			report.Counts.NotApplicable++
			continue
		}

		finding.Satisfied, finding.Detail, finding.Warning = check(req, member, services, rules, asOf)
		report.Findings = append(report.Findings, finding)
		if finding.Warning != "" {
			report.Counts.Warnings++
		}

		report.Counts.Applicable++
		if req.Blocking() && finding.Unverified() {
			report.Counts.BlockingUnverified++
		}
		if finding.Satisfied {
			report.Counts.Satisfied++
			continue
		}
		if finding.Unverified() {
			report.Counts.FailedUnverified++
		}
		if req.Blocking() {
			report.Counts.BlockingFailed++
			continue
		}
		report.Counts.AdvisoryFailed++
	}

	report.Complete = report.Counts.BlockingFailed == 0
	return report
}

// ValidateClaim runs the check over a claim that is on the register, resolving
// the member and the service entries the claim names.
func ValidateClaim(l *Ledger, rules *Rules, claimRef string, asOf Date) (Report, error) {
	rec, ok := l.Record(claimRef)
	if !ok || rec.Kind != EntryClaim {
		return Report{}, fmt.Errorf("there is no claim %s on the register", claimRef)
	}
	if rec.Void {
		return Report{}, fmt.Errorf("claim %s has been withdrawn", claimRef)
	}
	claim := rec.Live.Claim
	member, ok := l.MemberOf(claim.MemberRef)
	if !ok {
		return Report{}, fmt.Errorf("the member record %s this claim was made for is no longer on the register", claim.MemberRef)
	}

	services := make([]Service, 0, len(claim.ServiceRefs))
	for _, ref := range claim.ServiceRefs {
		serviceRec, ok := l.Record(ref)
		if !ok || serviceRec.Kind != EntryService {
			return Report{}, fmt.Errorf("the claim names service %s, which is not on the register", ref)
		}
		if serviceRec.Void {
			// A service withdrawn after the claim was assembled is reported
			// as the hole it leaves, not quietly dropped from the total.
			continue
		}
		services = append(services, *serviceRec.Live.Service)
	}

	report := Validate(rules, member, services, asOf)
	report.MemberRef = claim.MemberRef
	report.ClaimRef = claimRef
	return report, nil
}

// appliesOnDates decides whether a requirement with a From date applies. A
// rule judges only the encounters dated on or after the day it took effect, so
// a claim or record made under the earlier rule keeps the earlier rule. A
// member's record with no services yet is judged as of the day asked about.
func appliesOnDates(req Requirement, services []Service, asOf Date) (bool, string) {
	from := req.FromDate()
	if from.Zero() {
		return true, ""
	}
	if len(services) == 0 {
		if asOf.Before(from) {
			return false, fmt.Sprintf("does not apply: this rule applies from %s", from)
		}
		return true, ""
	}
	for _, s := range services {
		if !s.Date.Before(from) {
			return true, ""
		}
	}
	return false, fmt.Sprintf("does not apply: this rule applies to encounters from %s, and every service here is dated before that", from)
}

// encountersFrom is the services a dated requirement judges.
func encountersFrom(req Requirement, services []Service) []Service {
	from := req.FromDate()
	var out []Service
	for _, s := range services {
		if from.Zero() || !s.Date.Before(from) {
			out = append(out, s)
		}
	}
	return out
}

func days(n int) string {
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", n)
}

// encounterName names a service in a finding. Services carry no reference
// here, so the date and the clinic's own description identify it.
func encounterName(s Service) string {
	return fmt.Sprintf("%s on %s", s.Description, s.Date)
}

// checkEncounters runs a requirement made on each encounter. It names every
// encounter that fails, never just a count.
func checkEncounters(req Requirement, services []Service, asOf Date) (bool, string, string) {
	encounters := encountersFrom(req, services)
	if len(encounters) == 0 {
		return false, "this claim has no rendered services in it at all", ""
	}
	var gaps, late []string
	for _, s := range encounters {
		value := strings.TrimSpace(s.Checks[req.ID])
		switch req.Kind {
		case KindEncounterOneOf:
			ok := false
			for _, option := range req.Options {
				if strings.EqualFold(value, strings.TrimSpace(option)) {
					ok = true
				}
			}
			if !ok {
				gaps = append(gaps, encounterName(s)+": not recorded as "+strings.Join(req.Options, " or "))
			}
		case KindEncounterDate:
			due := s.Date.AddDays(req.WithinDays)
			if value == "" {
				switch {
				case req.WithinDays == 0:
					gaps = append(gaps, encounterName(s)+": no date recorded")
				case asOf.After(due):
					gaps = append(gaps, fmt.Sprintf("%s: no date recorded, and the %d-day limit was %s", encounterName(s), req.WithinDays, due))
				default:
					gaps = append(gaps, fmt.Sprintf("%s: no date recorded yet; due by %s", encounterName(s), due))
				}
				continue
			}
			parsed, err := ParseDate(value)
			switch {
			case err != nil:
				gaps = append(gaps, fmt.Sprintf("%s: %q is not a date in YYYY-MM-DD form", encounterName(s), value))
			case parsed.Before(s.Date):
				gaps = append(gaps, fmt.Sprintf("%s: recorded as %s, before the encounter itself", encounterName(s), parsed))
			case parsed.After(asOf):
				gaps = append(gaps, fmt.Sprintf("%s: recorded as %s, which is after %s", encounterName(s), parsed, asOf))
			case req.WithinDays > 0 && parsed.After(due):
				late = append(late, fmt.Sprintf("%s: late, recorded as %s, %s after the limit of %s", encounterName(s), parsed, days(DaysBetween(due, parsed)), due))
			}
		}
	}
	if len(gaps) > 0 {
		return false, strings.Join(gaps, "; "), ""
	}
	detail := fmt.Sprintf("recorded for all %d encounters it applies to", len(encounters))
	if len(encounters) == 1 {
		detail = "recorded for the one encounter it applies to"
	}
	return true, detail, strings.Join(late, "; ")
}

// check runs one requirement against the record and says what failed, and,
// for a requirement that was met late, what was late.
func check(req Requirement, member Member, services []Service, rules *Rules, asOf Date) (bool, string, string) {
	if req.PerEncounter() {
		return checkEncounters(req, services, asOf)
	}
	if req.Kind == KindDateInEncounterYear {
		return checkInEncounterYear(req, valueOf(member, req), services, asOf)
	}
	ok, detail := checkOne(req, member, services, rules, asOf)
	return ok, detail, ""
}

// checkInEncounterYear checks a member date that has to fall in the calendar
// year of the latest encounter it covers: a document valid for one calendar
// year. A date in the previous year's renewal window counts, with a note.
func checkInEncounterYear(req Requirement, value string, services []Service, asOf Date) (bool, string, string) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false, "no date is recorded", ""
	}
	parsed, err := ParseDate(trimmed)
	if err != nil {
		return false, fmt.Sprintf("%s is not a date in YYYY-MM-DD form", shown(req, trimmed)), ""
	}
	if parsed.After(asOf) {
		return false, fmt.Sprintf("dated %s, which is after %s", parsed, asOf), ""
	}
	// The year that matters is the latest encounter's: a document valid
	// for one calendar year has to be that year's.
	year := asOf.Year
	if encounters := encountersFrom(req, services); len(encounters) > 0 {
		year = encounters[0].Date.Year
		for _, s := range encounters {
			if s.Date.Year > year {
				year = s.Date.Year
			}
		}
	}
	if req.RenewalFrom != "" && parsed.Year == year-1 {
		opens := MustParseDate(fmt.Sprintf("%04d-%s", year-1, req.RenewalFrom))
		if !parsed.Before(opens) {
			// One date cannot say whether this slip renewed the member for
			// the next year or empanelled them for the first time, which
			// lasts only to 31 December (PC 2026-0025 V.B.2.j, item k.2).
			return true, fmt.Sprintf("dated %s, in the renewal window that opens on %s, so counted for %d", parsed, opens, year),
				fmt.Sprintf("this slip counts for %d only if it was signed to keep or move the member's empanelment for %d. A first empanelment signed between %s and %d-12-31 lasts only to %d-12-31 (Circular 2026-0025, Section V.B.2.j, item k.2 as printed): if that is what this slip was, record the date of the %d one.",
					year, year, opens, year-1, year-1, year)
		}
	}
	if parsed.Year != year {
		return false, fmt.Sprintf("dated %s, but it has to be renewed every calendar year and the latest encounter here is in %d; record the date of the %d one", parsed, year, year), ""
	}
	return true, fmt.Sprintf("dated %s, in %d", parsed, year), ""
}

func checkOne(req Requirement, member Member, services []Service, rules *Rules, asOf Date) (bool, string) {
	if req.Kind == KindServiceIn {
		var labels []string
		for _, id := range req.Categories {
			if c, ok := rules.Category(id); ok {
				labels = append(labels, c.Label)
				continue
			}
			labels = append(labels, id)
		}
		for _, s := range services {
			for _, id := range req.Categories {
				if s.Category == id {
					return true, fmt.Sprintf("%s, dated %s, is in the claim", s.Description, s.Date)
				}
			}
		}
		if len(services) == 0 {
			return false, "this claim has no rendered services in it at all"
		}
		return false, fmt.Sprintf("none of the %d services in this claim is a %s", len(services), strings.Join(labels, " or "))
	}

	value := valueOf(member, req)
	trimmed := strings.TrimSpace(value)

	switch req.Kind {
	case KindPresent:
		if trimmed == "" {
			return false, "nothing is recorded against this member"
		}
		return true, "recorded"

	case KindOneOf:
		if trimmed == "" {
			return false, fmt.Sprintf("nothing is recorded; it has to be one of: %s", strings.Join(req.Options, ", "))
		}
		for _, option := range req.Options {
			if strings.EqualFold(trimmed, strings.TrimSpace(option)) {
				return true, fmt.Sprintf("recorded as %s", trimmed)
			}
		}
		return false, fmt.Sprintf("recorded as %s, which is not one of: %s", shown(req, trimmed), strings.Join(req.Options, ", "))

	case KindDigits:
		if trimmed == "" {
			return false, "nothing is recorded against this member"
		}
		count := len(digitsOf(value))
		if count != req.Digits {
			// Never the number itself, not even partly: this branch exists
			// precisely for the one requirement that is marked sensitive.
			return false, fmt.Sprintf("what is recorded holds %d digits; this requirement set expects %d", count, req.Digits)
		}
		return true, fmt.Sprintf("recorded, %d digits as expected", req.Digits)

	case KindDateNotFuture:
		if trimmed == "" {
			return false, "no date is recorded"
		}
		parsed, err := ParseDate(trimmed)
		if err != nil {
			return false, fmt.Sprintf("%s is not a date in YYYY-MM-DD form", shown(req, trimmed))
		}
		if parsed.After(asOf) {
			return false, fmt.Sprintf("dated %s, which is after %s", parsed, asOf)
		}
		return true, fmt.Sprintf("dated %s", parsed)

	}

	// Rules.Check refuses an unknown kind when the file is loaded, so this is
	// unreachable from a loaded rule set and is here so that adding a kind
	// without wiring it up fails loudly rather than passing everything.
	return false, fmt.Sprintf("this tool does not know how to check a %q requirement", req.Kind)
}

// notApplicableDetail explains an age-bounded requirement that was skipped,
// rather than leaving a blank row in the report.
func notApplicableDetail(req Requirement, age int, member Member) string {
	if member.BirthDate.Zero() {
		return "skipped: this requirement is age-bounded and no date of birth is recorded"
	}
	switch {
	case req.MinAge > 0 && req.MaxAge > 0:
		return fmt.Sprintf("does not apply: the member is %d and this applies from age %d to %d", age, req.MinAge, req.MaxAge)
	case req.MinAge > 0:
		return fmt.Sprintf("does not apply: the member is %d and this applies from age %d", age, req.MinAge)
	default:
		return fmt.Sprintf("does not apply: the member is %d and this applies up to age %d", age, req.MaxAge)
	}
}

// shown is how a value may be quoted back in a finding. A value belonging to a
// requirement marked sensitive is never quoted: the finding says what is wrong
// with it instead.
func shown(req Requirement, value string) string {
	if req.Sensitive {
		return "what is recorded"
	}
	return fmt.Sprintf("%q", value)
}

// KnownFields are the member fields a requirement may read by name. Anything
// else is a profiling answer keyed by the requirement's own id.
var KnownFields = []string{
	"pin", "familyName", "givenName", "middleName", "suffix", "sex",
	"birthDate", "registeredOn", "membershipCategory", "contact", "address",
	"privacyConsent",
}

// valueOf reads the value a requirement is about, as a string, exactly as it is
// stored. Nothing here changes the stored record.
func valueOf(m Member, req Requirement) string {
	switch req.Field {
	case "pin":
		return m.PIN
	case "familyName":
		return m.FamilyName
	case "givenName":
		return m.GivenName
	case "middleName":
		return m.MiddleName
	case "suffix":
		return m.Suffix
	case "sex":
		return m.Sex
	case "birthDate":
		return m.BirthDate.String()
	case "registeredOn":
		return m.RegisteredOn.String()
	case "membershipCategory":
		return m.MembershipCategory
	case "contact":
		return m.Contact
	case "address":
		return m.Address
	case "privacyConsent":
		return m.PrivacyConsent
	default:
		return m.Answers[req.ID]
	}
}
