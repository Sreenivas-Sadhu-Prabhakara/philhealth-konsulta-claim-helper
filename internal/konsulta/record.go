package konsulta

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// The record this tool keeps is a claim register: what a clinic is going to
// tell PhilHealth it did, and for whom. That makes it money and a submission at
// the same time, so it is kept the way a book of account is kept and not the
// way a spreadsheet is kept.
//
//   - It is append-only. Nothing is edited in place and nothing is deleted.
//   - Nothing can be back-dated. The tool stamps every entry with its own clock
//     at the moment of the append; no caller supplies that stamp.
//   - A mistake is corrected by appending a new entry that names the entry it
//     corrects and says why. The original stays in the file, visible, marked as
//     superseded. An entry made in error is withdrawn the same way.
//
// The current state of the register is therefore a projection over the entries
// rather than a thing that is stored: whatever the file says happened, in the
// order it was appended, is the truth.

// EntryKind is what an entry is about.
type EntryKind string

const (
	EntryMember  EntryKind = "member"
	EntryService EntryKind = "service"
	EntryClaim   EntryKind = "claim"
)

var entryPrefix = map[EntryKind]string{EntryMember: "M", EntryService: "S", EntryClaim: "C"}

// Facility is who is claiming. It is typed in once and is not validated against
// anything: what PhilHealth accredits a YAKAP (formerly Konsulta) clinic with, and what
// identifier it issues them, is PhilHealth's to say and this tool asserts no
// format for it.
type Facility struct {
	Name                string `json:"name"`
	AccreditationNumber string `json:"accreditationNumber"`
	Address             string `json:"address"`
	Notes               string `json:"notes"`
}

// Member is one registered member's record: who they are, and the profiling
// answers recorded for them.
//
// Every value is stored exactly as it was typed. Nothing here is trimmed,
// case-folded, re-spaced or reformatted, because a member's name and a member's
// PIN are identifiers: a tool that tidies "de la Cruz" or strips the dashes out
// of a PIN has changed what the clinic said, and the export would no longer be
// what was entered.
type Member struct {
	// PIN is the PhilHealth Identification Number. It is sensitive personal
	// data: it is never written to a log, never put in a file name, and never
	// repeated back in an error message.
	PIN                string `json:"pin"`
	FamilyName         string `json:"familyName"`
	GivenName          string `json:"givenName"`
	MiddleName         string `json:"middleName"`
	Suffix             string `json:"suffix"`
	Sex                string `json:"sex"`
	BirthDate          Date   `json:"birthDate"`
	RegisteredOn       Date   `json:"registeredOn"`
	MembershipCategory string `json:"membershipCategory"`
	Contact            string `json:"contact"`
	Address            string `json:"address"`
	PrivacyConsent     string `json:"privacyConsent"`
	// Answers holds every profiling answer whose requirement lives in the
	// requirement set rather than in this struct, keyed by requirement id.
	// Profiling items change when PhilHealth changes them, so they live in the
	// editable file and not in Go types that would need a new release.
	Answers map[string]string `json:"answers"`
}

// Service is one thing the clinic rendered.
type Service struct {
	MemberRef   string   `json:"memberRef"`
	Date        Date     `json:"date"`
	Category    string   `json:"category"`
	Code        string   `json:"code"`
	Description string   `json:"description"`
	Quantity    int      `json:"quantity"`
	Amount      Centavos `json:"amountCentavos"`
	Notes       string   `json:"notes"`
	// Checks holds the answers to the requirements made on each encounter
	// (PCU check, upload date), keyed by requirement id. Absent on entries
	// recorded before such requirements existed, which read as unanswered.
	Checks map[string]string `json:"checks,omitempty"`
}

// Claim is a package assembled for one member over one period, naming the
// service entries it is made of.
type Claim struct {
	MemberRef   string   `json:"memberRef"`
	PeriodFrom  Date     `json:"periodFrom"`
	PeriodTo    Date     `json:"periodTo"`
	ServiceRefs []string `json:"serviceRefs"`
	Note        string   `json:"note"`
}

// Entry is one line of the register.
type Entry struct {
	ID   string    `json:"id"`
	Ref  string    `json:"ref"` // the logical record: the id of the first entry in this chain
	Kind EntryKind `json:"kind"`
	// RecordedAt is this tool's own clock at the moment of the append, in UTC.
	// It is never taken from a caller, so an entry cannot be back-dated.
	RecordedAt time.Time `json:"recordedAt"`
	// Corrects names the entry this one replaces or withdraws, and Reason says
	// why. Both are empty on an original entry and required on a correction.
	Corrects string `json:"corrects,omitempty"`
	Reason   string `json:"reason,omitempty"`
	// Void marks a withdrawal: the record is treated as never having been
	// made, while the entries that made it stay in the file.
	Void bool `json:"void,omitempty"`

	Member  *Member  `json:"member,omitempty"`
	Service *Service `json:"service,omitempty"`
	Claim   *Claim   `json:"claim,omitempty"`
}

// Ledger is the whole data file.
type Ledger struct {
	Facility Facility       `json:"facility"`
	Counters map[string]int `json:"counters"`
	Entries  []Entry        `json:"entries"`
}

// NewLedger starts an empty register.
func NewLedger() *Ledger {
	return &Ledger{Counters: map[string]int{}, Entries: []Entry{}}
}

// Normalise fills in the parts of a loaded file that an older or hand-edited
// copy might be missing. It never changes a value that is there: this is the
// one place a tolerant read happens, and it is tolerant only about structure.
func (l *Ledger) Normalise() {
	if l.Counters == nil {
		l.Counters = map[string]int{}
	}
	if l.Entries == nil {
		l.Entries = []Entry{}
	}
	for i := range l.Entries {
		if l.Entries[i].Ref == "" {
			l.Entries[i].Ref = l.Entries[i].ID
		}
		if l.Entries[i].Member != nil && l.Entries[i].Member.Answers == nil {
			l.Entries[i].Member.Answers = map[string]string{}
		}
	}
	// A hand-edited file could hold an id higher than the counter, which
	// would make the next append reuse an id. Raise the counters to fit.
	for _, e := range l.Entries {
		prefix, ok := entryPrefix[e.Kind]
		if !ok || !strings.HasPrefix(e.ID, prefix) {
			continue
		}
		var n int
		if _, err := fmt.Sscanf(e.ID[len(prefix):], "%d", &n); err == nil && n > l.Counters[string(e.Kind)] {
			l.Counters[string(e.Kind)] = n
		}
	}
}

func (l *Ledger) nextID(kind EntryKind) string {
	l.Counters[string(kind)]++
	return fmt.Sprintf("%s%04d", entryPrefix[kind], l.Counters[string(kind)])
}

// Record is one logical record as it now stands: the live entry, the entry
// chain behind it, and whether it has been withdrawn.
type Record struct {
	Ref     string    `json:"ref"`
	Kind    EntryKind `json:"kind"`
	Live    Entry     `json:"live"`
	History []Entry   `json:"history"`
	Void    bool      `json:"void"`
}

// project folds the entries into one record per Ref, in the order the entries
// were appended. The last entry in a chain wins, which is what append-only
// means: a correction does not rewrite history, it adds to it.
func (l *Ledger) project(kind EntryKind) []Record {
	index := map[string]*Record{}
	var order []string
	for _, e := range l.Entries {
		if e.Kind != kind {
			continue
		}
		rec, ok := index[e.Ref]
		if !ok {
			rec = &Record{Ref: e.Ref, Kind: kind}
			index[e.Ref] = rec
			order = append(order, e.Ref)
		}
		rec.History = append(rec.History, e)
		rec.Void = e.Void
		if !e.Void {
			rec.Live = e
		}
	}
	out := make([]Record, 0, len(order))
	for _, ref := range order {
		out = append(out, *index[ref])
	}
	return out
}

// Records lists every record of a kind, withdrawn ones included.
func (l *Ledger) Records(kind EntryKind) []Record { return l.project(kind) }

// LiveRecords lists the records of a kind that have not been withdrawn.
func (l *Ledger) LiveRecords(kind EntryKind) []Record {
	var out []Record
	for _, rec := range l.project(kind) {
		if !rec.Void {
			out = append(out, rec)
		}
	}
	return out
}

// Record finds one record by its logical reference.
func (l *Ledger) Record(ref string) (Record, bool) {
	for _, kind := range []EntryKind{EntryMember, EntryService, EntryClaim} {
		for _, rec := range l.project(kind) {
			if rec.Ref == ref {
				return rec, true
			}
		}
	}
	return Record{}, false
}

// MemberOf returns the member a reference names, as the record now stands.
func (l *Ledger) MemberOf(ref string) (Member, bool) {
	rec, ok := l.Record(ref)
	if !ok || rec.Void || rec.Kind != EntryMember || rec.Live.Member == nil {
		return Member{}, false
	}
	return *rec.Live.Member, true
}

// ServicesFor lists a member's live service records, earliest date first and
// then in the order they were entered.
func (l *Ledger) ServicesFor(memberRef string) []Record {
	var out []Record
	for _, rec := range l.LiveRecords(EntryService) {
		if rec.Live.Service != nil && rec.Live.Service.MemberRef == memberRef {
			out = append(out, rec)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Live.Service.Date.Before(out[j].Live.Service.Date)
	})
	return out
}

// entryByID finds one appended entry.
func (l *Ledger) entryByID(id string) (Entry, bool) {
	for _, e := range l.Entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// head reports whether an entry is the last one in its chain — the only entry a
// correction may be made against, so that two people correcting the same record
// cannot silently produce two divergent versions of it.
func (l *Ledger) head(id string) bool {
	e, ok := l.entryByID(id)
	if !ok {
		return false
	}
	for _, other := range l.Entries {
		if other.Corrects == e.ID {
			return false
		}
	}
	return true
}

// Append is the only way anything enters the register.
//
// The caller hands over what happened; this sets the id, the logical reference
// and the timestamp, validates the entry against the register as it stands, and
// adds it to the end. Nothing else in the tool writes to Entries.
func (l *Ledger) Append(e Entry, asOf Date) (Entry, error) {
	l.Normalise()

	if _, ok := entryPrefix[e.Kind]; !ok {
		return Entry{}, fmt.Errorf("%q is not a kind of entry this register holds", e.Kind)
	}

	// A correction has to name a live head of the same kind, and say why.
	if e.Corrects != "" {
		target, ok := l.entryByID(e.Corrects)
		if !ok {
			return Entry{}, fmt.Errorf("there is no entry %s to correct", e.Corrects)
		}
		if target.Kind != e.Kind {
			return Entry{}, fmt.Errorf("entry %s is a %s entry and cannot be corrected by a %s entry", e.Corrects, target.Kind, e.Kind)
		}
		if !l.head(e.Corrects) {
			return Entry{}, fmt.Errorf("entry %s has already been corrected; correct the entry that replaced it", e.Corrects)
		}
		if strings.TrimSpace(e.Reason) == "" {
			return Entry{}, fmt.Errorf("a correction has to say why it was made")
		}
		e.Ref = target.Ref
	} else {
		if e.Void {
			return Entry{}, fmt.Errorf("a withdrawal has to name the entry it withdraws")
		}
		if strings.TrimSpace(e.Reason) != "" {
			return Entry{}, fmt.Errorf("only a correction carries a reason")
		}
	}

	if e.Void {
		// A withdrawal says that a record should never have been made. It
		// carries no payload: the payload is in the entries it withdraws.
		e.Member, e.Service, e.Claim = nil, nil, nil
	} else if err := l.validatePayload(&e, asOf); err != nil {
		return Entry{}, err
	}

	e.ID = l.nextID(e.Kind)
	if e.Ref == "" {
		e.Ref = e.ID
	}
	// The register's own clock, always. Nothing a caller sends can set this,
	// which is what stops an entry being back-dated.
	e.RecordedAt = time.Now().UTC()

	l.Entries = append(l.Entries, e)
	return e, nil
}

// validatePayload checks an entry that carries one, against the register as it
// stands. These are refusals, not findings: a service dated next week or a
// claim for a member who is not on the register is a broken record rather than
// an incomplete one, and the completeness check is a separate question asked of
// records that are at least coherent.
func (l *Ledger) validatePayload(e *Entry, asOf Date) error {
	switch e.Kind {
	case EntryMember:
		if e.Member == nil {
			return fmt.Errorf("a member entry has no member in it")
		}
		if e.Member.Answers == nil {
			e.Member.Answers = map[string]string{}
		}
		if strings.TrimSpace(e.Member.PIN) == "" {
			return fmt.Errorf("a member record needs a PhilHealth Identification Number")
		}
		// The PIN is matched on its digits, so the same member typed with and
		// without separators is caught as the duplicate it is. The message
		// never repeats the number itself.
		mine := digitsOf(e.Member.PIN)
		for _, rec := range l.LiveRecords(EntryMember) {
			if rec.Ref == e.Ref || rec.Live.Member == nil {
				continue
			}
			if digitsOf(rec.Live.Member.PIN) == mine {
				return fmt.Errorf("that PhilHealth Identification Number is already on the register, as record %s; correct that record rather than adding a second one", rec.Ref)
			}
		}
		if !e.Member.BirthDate.Zero() && e.Member.BirthDate.After(asOf) {
			return fmt.Errorf("that date of birth is in the future")
		}
		if !e.Member.RegisteredOn.Zero() && e.Member.RegisteredOn.After(asOf) {
			return fmt.Errorf("the registration date is in the future; a member cannot be registered on a day that has not happened")
		}

	case EntryService:
		if e.Service == nil {
			return fmt.Errorf("a service entry has no service in it")
		}
		if _, ok := l.MemberOf(e.Service.MemberRef); !ok {
			return fmt.Errorf("there is no member record %s on the register", e.Service.MemberRef)
		}
		if e.Service.Date.Zero() {
			return fmt.Errorf("a rendered service needs the date it was rendered")
		}
		if e.Service.Date.After(asOf) {
			return fmt.Errorf("that service is dated %s, which is in the future; a service cannot be claimed before it is rendered", e.Service.Date)
		}
		if strings.TrimSpace(e.Service.Category) == "" {
			return fmt.Errorf("a rendered service needs a category")
		}
		if e.Service.Quantity < 1 {
			return fmt.Errorf("a rendered service needs a quantity of at least one")
		}
		if e.Service.Amount < 0 {
			return fmt.Errorf("a rendered service cannot carry a negative amount")
		}

	case EntryClaim:
		if e.Claim == nil {
			return fmt.Errorf("a claim entry has no claim in it")
		}
		if _, ok := l.MemberOf(e.Claim.MemberRef); !ok {
			return fmt.Errorf("there is no member record %s on the register", e.Claim.MemberRef)
		}
		if e.Claim.PeriodFrom.Zero() || e.Claim.PeriodTo.Zero() {
			return fmt.Errorf("a claim needs the period it covers")
		}
		if e.Claim.PeriodTo.Before(e.Claim.PeriodFrom) {
			return fmt.Errorf("the claim period ends on %s, before it starts on %s", e.Claim.PeriodTo, e.Claim.PeriodFrom)
		}
		if e.Claim.PeriodTo.After(asOf) {
			return fmt.Errorf("the claim period ends on %s, which has not happened yet", e.Claim.PeriodTo)
		}
		if len(e.Claim.ServiceRefs) == 0 {
			return fmt.Errorf("a claim has to name the services it is made of")
		}
		seen := map[string]bool{}
		for _, ref := range e.Claim.ServiceRefs {
			if seen[ref] {
				return fmt.Errorf("service %s is named twice in the same claim", ref)
			}
			seen[ref] = true
			rec, ok := l.Record(ref)
			if !ok || rec.Kind != EntryService {
				return fmt.Errorf("there is no service record %s on the register", ref)
			}
			if rec.Void {
				return fmt.Errorf("service %s has been withdrawn and cannot be claimed", ref)
			}
			service := rec.Live.Service
			if service.MemberRef != e.Claim.MemberRef {
				return fmt.Errorf("service %s was rendered to another member", ref)
			}
			if service.Date.Before(e.Claim.PeriodFrom) || service.Date.After(e.Claim.PeriodTo) {
				return fmt.Errorf("service %s is dated %s, outside the claim period", ref, service.Date)
			}
		}
	}
	return nil
}

// digitsOf keeps only the digits in a string. It is used to compare two PINs
// and to count the digits in one; it never replaces the stored value, which
// stays exactly as the clinic typed it.
func digitsOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// DisplayName is a member's name for a screen or a printed sheet, in the order
// a Philippine form prints it. It never includes the PIN.
func (m Member) DisplayName() string {
	parts := []string{m.GivenName, m.MiddleName, m.FamilyName, m.Suffix}
	var kept []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			kept = append(kept, p)
		}
	}
	if len(kept) == 0 {
		return "(no name recorded)"
	}
	return strings.Join(kept, " ")
}

// MaskedPIN is the only form of the PIN that goes anywhere other than the data
// file and the export: the last four digits, which is enough for a clerk to
// tell two members apart and not enough to be an identifier on its own.
func (m Member) MaskedPIN() string {
	digits := digitsOf(m.PIN)
	if digits == "" {
		return ""
	}
	if len(digits) <= 4 {
		return strings.Repeat("•", len(digits))
	}
	return strings.Repeat("•", len(digits)-4) + digits[len(digits)-4:]
}
