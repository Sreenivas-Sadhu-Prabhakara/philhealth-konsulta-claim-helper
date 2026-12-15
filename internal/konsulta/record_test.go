package konsulta

import (
	"strings"
	"testing"
	"time"
)

func ledgerWithMember(t *testing.T) (*Ledger, string) {
	t.Helper()
	l := NewLedger()
	entry, err := l.Append(Entry{Kind: EntryMember, Member: ptr(completeMember())}, MustParseDate(theAsOfDay))
	if err != nil {
		t.Fatalf("registering a member: %v", err)
	}
	return l, entry.Ref
}

func ptr[T any](v T) *T { return &v }

func TestAppendStampsItsOwnClockAndIdentifiers(t *testing.T) {
	l := NewLedger()
	before := time.Now().UTC()

	// A caller trying to back-date an entry: the timestamp it sent is
	// discarded, because the register's own clock is the only one that writes.
	entry, err := l.Append(Entry{
		Kind:       EntryMember,
		Member:     ptr(completeMember()),
		RecordedAt: time.Date(2019, time.January, 1, 0, 0, 0, 0, time.UTC),
	}, MustParseDate(theAsOfDay))
	if err != nil {
		t.Fatal(err)
	}

	if entry.ID != "M0001" {
		t.Fatalf("id = %q, want M0001", entry.ID)
	}
	if entry.Ref != entry.ID {
		t.Fatalf("ref = %q, want it to be its own id on an original entry", entry.Ref)
	}
	if entry.RecordedAt.Before(before) {
		t.Fatalf("recordedAt = %s, which is before the append; a caller back-dated the register", entry.RecordedAt)
	}
	if entry.RecordedAt.Location() != time.UTC {
		t.Fatalf("recordedAt is in %s, not UTC", entry.RecordedAt.Location())
	}
}

func TestACorrectionIsANewEntryAndTheOriginalStays(t *testing.T) {
	l, ref := ledgerWithMember(t)

	fixed := completeMember()
	fixed.FamilyName = "Dela Cruz" // as it is spelled on her PhilHealth ID
	corrected, err := l.Append(Entry{
		Kind: EntryMember, Member: ptr(fixed),
		Corrects: "M0001", Reason: "family name spelled as it appears on her PhilHealth ID",
	}, MustParseDate(theAsOfDay))
	if err != nil {
		t.Fatalf("correcting a member record: %v", err)
	}

	if corrected.ID != "M0002" {
		t.Fatalf("the correction took id %q; it must be a new entry", corrected.ID)
	}
	if corrected.Ref != ref {
		t.Fatalf("the correction has ref %q, want %q — it is the same member", corrected.Ref, ref)
	}
	if len(l.Entries) != 2 {
		t.Fatalf("the register holds %d entries; a correction must not replace the original", len(l.Entries))
	}
	if l.Entries[0].Member.FamilyName != "de la Cruz" {
		t.Fatalf("the original entry now reads %q; it must be untouched", l.Entries[0].Member.FamilyName)
	}

	member, ok := l.MemberOf(ref)
	if !ok {
		t.Fatal("the member is no longer on the register")
	}
	if member.FamilyName != "Dela Cruz" {
		t.Fatalf("the live record reads %q, want the corrected spelling", member.FamilyName)
	}

	rec, _ := l.Record(ref)
	if len(rec.History) != 2 || rec.History[0].ID != "M0001" {
		t.Fatalf("history = %d entries; both have to be visible", len(rec.History))
	}
	if rec.History[1].Reason == "" {
		t.Fatal("the correction does not carry its reason")
	}
}

func TestCorrectionRules(t *testing.T) {
	cases := []struct {
		name    string
		entry   func(l *Ledger) Entry
		wantHas string
	}{
		{
			name: "a correction with no reason",
			entry: func(*Ledger) Entry {
				return Entry{Kind: EntryMember, Member: ptr(completeMember()), Corrects: "M0001"}
			},
			wantHas: "has to say why",
		},
		{
			name: "a correction of an entry that does not exist",
			entry: func(*Ledger) Entry {
				return Entry{Kind: EntryMember, Member: ptr(completeMember()), Corrects: "M0404", Reason: "x"}
			},
			wantHas: "no entry M0404",
		},
		{
			name: "a correction of the wrong kind of entry",
			entry: func(*Ledger) Entry {
				return Entry{Kind: EntryService, Corrects: "M0001", Reason: "x",
					Service: &Service{MemberRef: "M0001", Date: MustParseDate("2026-03-01"), Category: "consultation", Quantity: 1}}
			},
			wantHas: "cannot be corrected by",
		},
		{
			name: "a reason on an entry that corrects nothing",
			entry: func(*Ledger) Entry {
				return Entry{Kind: EntryMember, Member: ptr(completeMember()), Reason: "just because"}
			},
			wantHas: "only a correction carries a reason",
		},
		{
			name: "a withdrawal that names nothing",
			entry: func(*Ledger) Entry {
				return Entry{Kind: EntryMember, Void: true}
			},
			wantHas: "name the entry it withdraws",
		},
		{
			name: "an entry of a kind the register does not hold",
			entry: func(*Ledger) Entry {
				return Entry{Kind: "invoice"}
			},
			wantHas: "not a kind of entry",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l, _ := ledgerWithMember(t)
			if _, err := l.Append(c.entry(l), MustParseDate(theAsOfDay)); err == nil {
				t.Fatal("the entry was accepted")
			} else if !strings.Contains(err.Error(), c.wantHas) {
				t.Fatalf("error %q does not mention %q", err, c.wantHas)
			}
			if len(l.Entries) != 1 {
				t.Fatalf("a refused entry left %d entries behind", len(l.Entries))
			}
		})
	}
}

func TestOnlyTheHeadOfAChainCanBeCorrected(t *testing.T) {
	l, _ := ledgerWithMember(t)
	first := completeMember()
	first.Contact = "0917 555 0102"
	if _, err := l.Append(Entry{Kind: EntryMember, Member: ptr(first), Corrects: "M0001", Reason: "new number"},
		MustParseDate(theAsOfDay)); err != nil {
		t.Fatal(err)
	}

	// Correcting M0001 again would fork the record into two versions with no
	// way to tell which is current.
	_, err := l.Append(Entry{Kind: EntryMember, Member: ptr(completeMember()), Corrects: "M0001", Reason: "second go"},
		MustParseDate(theAsOfDay))
	if err == nil {
		t.Fatal("an already-corrected entry was corrected again")
	}
	if !strings.Contains(err.Error(), "already been corrected") {
		t.Fatalf("error = %q", err)
	}
}

func TestWithdrawalHidesTheRecordAndKeepsTheEntries(t *testing.T) {
	l, ref := ledgerWithMember(t)
	if _, err := l.Append(Entry{Kind: EntryMember, Corrects: "M0001", Void: true,
		Reason: "registered twice by mistake"}, MustParseDate(theAsOfDay)); err != nil {
		t.Fatal(err)
	}

	if _, ok := l.MemberOf(ref); ok {
		t.Fatal("a withdrawn member record is still live")
	}
	if len(l.LiveRecords(EntryMember)) != 0 {
		t.Fatal("a withdrawn record still counts as live")
	}
	if len(l.Records(EntryMember)) != 1 {
		t.Fatal("the withdrawn record disappeared from the register")
	}
	if len(l.Entries) != 2 {
		t.Fatalf("the register holds %d entries; a withdrawal is an entry, not a deletion", len(l.Entries))
	}
	rec, _ := l.Record(ref)
	if !rec.Void || rec.History[1].Reason == "" {
		t.Fatalf("the withdrawal does not record itself: %+v", rec)
	}
}

func TestTheSamePINCannotBeRegisteredTwiceAndTheRefusalNeverRepeatsIt(t *testing.T) {
	l, _ := ledgerWithMember(t)

	second := completeMember()
	second.GivenName = "Someone Else"
	second.PIN = "012345678901" // the same number, typed without separators

	_, err := l.Append(Entry{Kind: EntryMember, Member: ptr(second)}, MustParseDate(theAsOfDay))
	if err == nil {
		t.Fatal("the same PIN was registered twice")
	}
	if !strings.Contains(err.Error(), "already on the register") || !strings.Contains(err.Error(), "M0001") {
		t.Fatalf("error = %q; it has to point at the record that already holds it", err)
	}
	for _, digits := range []string{"012345678901", "234567890", "0123"} {
		if strings.Contains(err.Error(), digits) {
			t.Fatalf("the refusal repeats part of the PIN (%s): %q", digits, err)
		}
	}
}

func TestNothingCanBeDatedInTheFuture(t *testing.T) {
	asOf := MustParseDate(theAsOfDay)

	t.Run("a member registered tomorrow", func(t *testing.T) {
		l := NewLedger()
		m := completeMember()
		m.RegisteredOn = MustParseDate("2026-03-05")
		if _, err := l.Append(Entry{Kind: EntryMember, Member: ptr(m)}, asOf); err == nil ||
			!strings.Contains(err.Error(), "in the future") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a date of birth in the future", func(t *testing.T) {
		l := NewLedger()
		m := completeMember()
		m.BirthDate = MustParseDate("2027-01-01")
		if _, err := l.Append(Entry{Kind: EntryMember, Member: ptr(m)}, asOf); err == nil ||
			!strings.Contains(err.Error(), "future") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a service rendered tomorrow", func(t *testing.T) {
		l, ref := ledgerWithMember(t)
		_, err := l.Append(Entry{Kind: EntryService, Service: &Service{
			MemberRef: ref, Date: MustParseDate("2026-03-05"), Category: "consultation",
			Description: "Consultation", Quantity: 1,
		}}, asOf)
		if err == nil || !strings.Contains(err.Error(), "before it is rendered") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a claim period that has not finished", func(t *testing.T) {
		l, ref := ledgerWithMember(t)
		service := mustService(t, l, ref, "2026-03-01", "consultation")
		_, err := l.Append(Entry{Kind: EntryClaim, Claim: &Claim{
			MemberRef: ref, PeriodFrom: MustParseDate("2026-03-01"), PeriodTo: MustParseDate("2026-03-31"),
			ServiceRefs: []string{service},
		}}, asOf)
		if err == nil || !strings.Contains(err.Error(), "has not happened yet") {
			t.Fatalf("err = %v", err)
		}
	})
}

func mustService(t *testing.T, l *Ledger, memberRef, date, category string) string {
	t.Helper()
	entry, err := l.Append(Entry{Kind: EntryService, Service: &Service{
		MemberRef: memberRef, Date: MustParseDate(date), Category: category,
		Description: "A rendered service", Quantity: 1, Amount: 0,
	}}, MustParseDate(theAsOfDay))
	if err != nil {
		t.Fatalf("recording a service: %v", err)
	}
	return entry.Ref
}

func TestServiceEntryValidation(t *testing.T) {
	asOf := MustParseDate(theAsOfDay)
	cases := []struct {
		name    string
		service Service
		wantHas string
	}{
		{name: "no member", service: Service{MemberRef: "M9999", Date: MustParseDate("2026-03-01"),
			Category: "consultation", Quantity: 1}, wantHas: "no member record"},
		{name: "no date", service: Service{Category: "consultation", Quantity: 1}, wantHas: "needs the date"},
		{name: "no category", service: Service{Date: MustParseDate("2026-03-01"), Quantity: 1}, wantHas: "needs a category"},
		{name: "no quantity", service: Service{Date: MustParseDate("2026-03-01"), Category: "consultation"},
			wantHas: "quantity of at least one"},
		{name: "a negative amount", service: Service{Date: MustParseDate("2026-03-01"), Category: "consultation",
			Quantity: 1, Amount: -100}, wantHas: "negative amount"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l, ref := ledgerWithMember(t)
			service := c.service
			if service.MemberRef == "" {
				service.MemberRef = ref
			}
			if _, err := l.Append(Entry{Kind: EntryService, Service: &service}, asOf); err == nil {
				t.Fatal("the service was accepted")
			} else if !strings.Contains(err.Error(), c.wantHas) {
				t.Fatalf("error %q does not mention %q", err, c.wantHas)
			}
		})
	}
}

func TestClaimMustNameServicesThatExistBelongAndFit(t *testing.T) {
	asOf := MustParseDate(theAsOfDay)

	t.Run("a service outside the period", func(t *testing.T) {
		l, ref := ledgerWithMember(t)
		service := mustService(t, l, ref, "2026-01-05", "consultation")
		_, err := l.Append(Entry{Kind: EntryClaim, Claim: &Claim{
			MemberRef: ref, PeriodFrom: MustParseDate("2026-02-01"), PeriodTo: MustParseDate("2026-02-28"),
			ServiceRefs: []string{service},
		}}, asOf)
		if err == nil || !strings.Contains(err.Error(), "outside the claim period") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("another member's service", func(t *testing.T) {
		l, ref := ledgerWithMember(t)
		other := completeMember()
		other.PIN = "09-876543210-9"
		otherEntry, err := l.Append(Entry{Kind: EntryMember, Member: ptr(other)}, asOf)
		if err != nil {
			t.Fatal(err)
		}
		service := mustService(t, l, otherEntry.Ref, "2026-02-10", "consultation")
		_, err = l.Append(Entry{Kind: EntryClaim, Claim: &Claim{
			MemberRef: ref, PeriodFrom: MustParseDate("2026-02-01"), PeriodTo: MustParseDate("2026-02-28"),
			ServiceRefs: []string{service},
		}}, asOf)
		if err == nil || !strings.Contains(err.Error(), "another member") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a withdrawn service", func(t *testing.T) {
		l, ref := ledgerWithMember(t)
		service := mustService(t, l, ref, "2026-02-10", "consultation")
		if _, err := l.Append(Entry{Kind: EntryService, Corrects: service, Void: true,
			Reason: "entered twice"}, asOf); err != nil {
			t.Fatal(err)
		}
		_, err := l.Append(Entry{Kind: EntryClaim, Claim: &Claim{
			MemberRef: ref, PeriodFrom: MustParseDate("2026-02-01"), PeriodTo: MustParseDate("2026-02-28"),
			ServiceRefs: []string{service},
		}}, asOf)
		if err == nil || !strings.Contains(err.Error(), "withdrawn") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("the same service twice", func(t *testing.T) {
		l, ref := ledgerWithMember(t)
		service := mustService(t, l, ref, "2026-02-10", "consultation")
		_, err := l.Append(Entry{Kind: EntryClaim, Claim: &Claim{
			MemberRef: ref, PeriodFrom: MustParseDate("2026-02-01"), PeriodTo: MustParseDate("2026-02-28"),
			ServiceRefs: []string{service, service},
		}}, asOf)
		if err == nil || !strings.Contains(err.Error(), "named twice") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("no services at all", func(t *testing.T) {
		l, ref := ledgerWithMember(t)
		_, err := l.Append(Entry{Kind: EntryClaim, Claim: &Claim{
			MemberRef: ref, PeriodFrom: MustParseDate("2026-02-01"), PeriodTo: MustParseDate("2026-02-28"),
		}}, asOf)
		if err == nil || !strings.Contains(err.Error(), "name the services") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a period that ends before it starts", func(t *testing.T) {
		l, ref := ledgerWithMember(t)
		service := mustService(t, l, ref, "2026-02-10", "consultation")
		_, err := l.Append(Entry{Kind: EntryClaim, Claim: &Claim{
			MemberRef: ref, PeriodFrom: MustParseDate("2026-02-28"), PeriodTo: MustParseDate("2026-02-01"),
			ServiceRefs: []string{service},
		}}, asOf)
		if err == nil || !strings.Contains(err.Error(), "before it starts") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestServicesForAMemberComeBackInDateOrder(t *testing.T) {
	l, ref := ledgerWithMember(t)
	mustService(t, l, ref, "2026-02-20", "screening")
	mustService(t, l, ref, "2026-01-05", "consultation")
	mustService(t, l, ref, "2026-03-01", "laboratory")

	got := l.ServicesFor(ref)
	if len(got) != 3 {
		t.Fatalf("got %d services", len(got))
	}
	want := []string{"2026-01-05", "2026-02-20", "2026-03-01"}
	for i, date := range want {
		if got[i].Live.Service.Date.String() != date {
			t.Fatalf("service %d is dated %s, want %s", i, got[i].Live.Service.Date, date)
		}
	}
}

func TestMaskedPINShowsNoMoreThanTheLastFourDigits(t *testing.T) {
	cases := []struct{ pin, want string }{
		{"01-234567890-1", "••••••••8901"},
		{"012345678901", "••••••••8901"},
		{"1234", "••••"},
		{"12", "••"},
		{"", ""},
	}
	for _, c := range cases {
		if got := (Member{PIN: c.pin}).MaskedPIN(); got != c.want {
			t.Fatalf("MaskedPIN(%q) = %q, want %q", c.pin, got, c.want)
		}
	}
}

func TestNormaliseRaisesTheCountersOfAHandEditedFile(t *testing.T) {
	l := &Ledger{Entries: []Entry{
		{ID: "M0007", Kind: EntryMember, Member: ptr(completeMember())},
	}}
	l.Normalise()
	if l.Entries[0].Ref != "M0007" {
		t.Fatalf("ref = %q; an entry with no ref is its own record", l.Entries[0].Ref)
	}
	entry, err := l.Append(Entry{Kind: EntryMember, Member: ptr(func() Member {
		m := completeMember()
		m.PIN = "09-876543210-9"
		return m
	}())}, MustParseDate(theAsOfDay))
	if err != nil {
		t.Fatal(err)
	}
	if entry.ID != "M0008" {
		t.Fatalf("the next id was %q; a hand-edited file must not make the register reuse one", entry.ID)
	}
}
