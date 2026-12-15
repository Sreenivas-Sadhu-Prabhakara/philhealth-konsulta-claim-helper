package konsulta

import (
	"bytes"
	"strings"
	"testing"
)

// awkwardMember is a record full of the things a tidying tool would quietly
// change: an accent, a double space inside a name, a lower-case particle, a PIN
// written with the separators the clinic's own copy uses.
func awkwardMember() Member {
	m := completeMember()
	m.PIN = "01-234567890-1"
	m.FamilyName = "de la  Cruz"
	m.GivenName = "María-José"
	m.MiddleName = "Reyes y Santos"
	m.Suffix = "III"
	m.Address = "12 Sampaguita St.,  Brgy. Malusak, Santa Rosa, Laguna 4026"
	m.Answers["allergies"] = `"amoxicillin", per the member`
	return m
}

func packagedClaim(t *testing.T) (*Ledger, *Rules, string) {
	t.Helper()
	asOf := MustParseDate(theAsOfDay)
	l := NewLedger()
	l.Facility = Facility{Name: "Santa Rosa Family Health Clinic", AccreditationNumber: "whatever PhilHealth issued us"}

	member, err := l.Append(Entry{Kind: EntryMember, Member: ptr(awkwardMember())}, asOf)
	if err != nil {
		t.Fatal(err)
	}
	// A correction, so the trail has something in it worth carrying.
	fixed := awkwardMember()
	fixed.Contact = "0917 555 0199"
	if _, err := l.Append(Entry{Kind: EntryMember, Member: ptr(fixed), Corrects: member.ID,
		Reason: "she gave a new mobile number at the March visit"}, asOf); err != nil {
		t.Fatal(err)
	}

	first, err := l.Append(Entry{Kind: EntryService, Service: &Service{
		MemberRef: member.Ref, Date: MustParseDate("2026-03-02"), Category: "consultation",
		Code: "the code our PhilHealth officer gave us", Description: `Consultation — "follow-up", 2nd visit`,
		Quantity: 1, Amount: 25000, Notes: "seen at 09:15",
	}}, asOf)
	if err != nil {
		t.Fatal(err)
	}
	second, err := l.Append(Entry{Kind: EntryService, Service: &Service{
		MemberRef: member.Ref, Date: MustParseDate("2026-03-02"), Category: "screening",
		Description: "Blood pressure and blood sugar screening", Quantity: 1, Amount: 7550,
	}}, asOf)
	if err != nil {
		t.Fatal(err)
	}

	claim, err := l.Append(Entry{Kind: EntryClaim, Claim: &Claim{
		MemberRef: member.Ref, PeriodFrom: MustParseDate("2026-03-01"), PeriodTo: MustParseDate("2026-03-03"),
		ServiceRefs: []string{first.Ref, second.Ref}, Note: "March visit",
	}}, asOf)
	if err != nil {
		t.Fatal(err)
	}

	return l, shippedRules(t), claim.Ref
}

func TestTheExportIsExactlyWhatWasEntered(t *testing.T) {
	l, rules, claimRef := packagedClaim(t)

	pkg, err := BuildPackage(l, rules, claimRef, MustParseDate(theAsOfDay))
	if err != nil {
		t.Fatal(err)
	}

	// Nothing on the way out is trimmed, re-spaced, re-cased or reformatted.
	if pkg.Member.FamilyName != "de la  Cruz" {
		t.Fatalf("family name exported as %q; it was entered as %q", pkg.Member.FamilyName, "de la  Cruz")
	}
	if pkg.Member.GivenName != "María-José" {
		t.Fatalf("given name exported as %q", pkg.Member.GivenName)
	}
	if pkg.Member.PIN != "01-234567890-1" {
		t.Fatalf("the PIN exported as %q; separators the clinic typed are part of what it typed", pkg.Member.PIN)
	}
	if pkg.Services[0].Service.Description != `Consultation — "follow-up", 2nd visit` {
		t.Fatalf("description exported as %q", pkg.Services[0].Service.Description)
	}
	if pkg.Services[0].Service.Date.String() != "2026-03-02" {
		t.Fatalf("date of service exported as %q", pkg.Services[0].Service.Date)
	}
	if pkg.Total != 32550 {
		t.Fatalf("total = %d centavos, want 32550 (₱325.50)", pkg.Total)
	}

	raw, err := pkg.Encode()
	if err != nil {
		t.Fatal(err)
	}
	// An amount is a whole number of centavos in the file itself, so no
	// reader anywhere can turn it into a float and back.
	if !bytes.Contains(raw, []byte(`"totalCentavos": 32550`)) {
		t.Fatal("the exported total is not a whole number of centavos")
	}

	back, err := ReadPackage(raw)
	if err != nil {
		t.Fatalf("the export does not read back: %v", err)
	}
	again, err := back.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, again) {
		t.Fatal("the export does not round-trip byte for byte")
	}

	if back.Member.PIN != pkg.Member.PIN || back.Member.FamilyName != pkg.Member.FamilyName ||
		back.Claim.PeriodFrom != pkg.Claim.PeriodFrom || back.Total != pkg.Total {
		t.Fatal("a value changed on the way through the file")
	}
	if len(back.Report.Findings) != len(pkg.Report.Findings) {
		t.Fatal("the completeness report did not survive the round trip")
	}
}

func TestThePackageSaysWhatItIsAndIsNot(t *testing.T) {
	l, rules, claimRef := packagedClaim(t)
	pkg, err := BuildPackage(l, rules, claimRef, MustParseDate(theAsOfDay))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(pkg.Disclaimer, "NOT a PhilHealth submission") {
		t.Fatalf("the package does not say it is not a PhilHealth submission file: %q", pkg.Disclaimer)
	}
	if !strings.Contains(strings.ToLower(pkg.Report.Notice), "philhealth konsulta circular") {
		t.Fatal("the package carries a verdict without the standing of the rules behind it")
	}
	if pkg.Report.Counts.BlockingUnverified == 0 {
		t.Fatal("the package's verdict does not say how much of its rule set is unsourced")
	}

	// The trail carries the member correction, so a reader can see that the
	// contact number was changed, when, and why.
	var reasons []string
	for _, e := range pkg.Trail {
		if e.Reason != "" {
			reasons = append(reasons, e.Reason)
		}
	}
	if len(reasons) != 1 || !strings.Contains(reasons[0], "new mobile number") {
		t.Fatalf("the trail does not carry the correction: %v", reasons)
	}
	if len(pkg.Trail) != 5 {
		t.Fatalf("the trail holds %d entries; want the two member entries, the two services and the claim", len(pkg.Trail))
	}
}

func TestExportNameCarriesNoPersonalData(t *testing.T) {
	cases := []struct{ ref, on, want string }{
		{"C0001", "2026-03-04", "konsulta-claim-C0001-2026-03-04.json"},
		{"C0042", "", "konsulta-claim-C0042.json"},
		{"../../etc/passwd", "2026-03-04", "konsulta-claim-etcpasswd-2026-03-04.json"},
		{"", "2026-03-04", "konsulta-claim-claim-2026-03-04.json"},
	}
	for _, c := range cases {
		if got := ExportName(c.ref, MustParseDate(c.on)); got != c.want {
			t.Fatalf("ExportName(%q, %q) = %q, want %q", c.ref, c.on, got, c.want)
		}
	}

	l, rules, claimRef := packagedClaim(t)
	pkg, err := BuildPackage(l, rules, claimRef, MustParseDate(theAsOfDay))
	if err != nil {
		t.Fatal(err)
	}
	name := ExportName(claimRef, MustParseDate(theAsOfDay))
	for _, forbidden := range []string{"234567890", "012345678901", "Cruz", "Mar"} {
		if strings.Contains(name, forbidden) {
			t.Fatalf("the export name %q carries %q, which is personal data", name, forbidden)
		}
	}
	if pkg.Member.PIN == "" {
		t.Fatal("the package itself should still hold the PIN; it is the clinic's own record")
	}
}

func TestAServiceWithdrawnAfterTheClaimLeavesAHole(t *testing.T) {
	l, rules, claimRef := packagedClaim(t)

	// The consultation was entered twice and one copy is withdrawn after the
	// claim was assembled. The claim must not quietly keep claiming it.
	rec, _ := l.Record(claimRef)
	consultation := rec.Live.Claim.ServiceRefs[0]
	serviceRec, _ := l.Record(consultation)
	if _, err := l.Append(Entry{Kind: EntryService, Corrects: serviceRec.Live.ID, Void: true,
		Reason: "the same consultation was entered twice"}, MustParseDate(theAsOfDay)); err != nil {
		t.Fatal(err)
	}

	pkg, err := BuildPackage(l, rules, claimRef, MustParseDate(theAsOfDay))
	if err != nil {
		t.Fatal(err)
	}
	if len(pkg.Services) != 1 {
		t.Fatalf("the package still holds %d services", len(pkg.Services))
	}
	if pkg.Total != 7550 {
		t.Fatalf("total = %d centavos, want 7550 with the withdrawn consultation out of it", pkg.Total)
	}
	if pkg.Report.Complete {
		t.Fatal("a claim whose only consultation has been withdrawn still reads as complete")
	}
	f := findingFor(t, pkg.Report, "consultationService")
	if f.Satisfied || !strings.Contains(f.Detail, "none of the 1 services") {
		t.Fatalf("the hole is not explained: %+v", f)
	}
}

func TestBuildPackageRefusesWhatIsNotThere(t *testing.T) {
	l, rules, claimRef := packagedClaim(t)
	if _, err := BuildPackage(l, rules, "C9999", MustParseDate(theAsOfDay)); err == nil {
		t.Fatal("a claim that is not on the register was exported")
	}

	rec, _ := l.Record(claimRef)
	if _, err := l.Append(Entry{Kind: EntryClaim, Corrects: rec.Live.ID, Void: true,
		Reason: "assembled against the wrong period"}, MustParseDate(theAsOfDay)); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildPackage(l, rules, claimRef, MustParseDate(theAsOfDay)); err == nil ||
		!strings.Contains(err.Error(), "withdrawn") {
		t.Fatalf("a withdrawn claim was exported: %v", err)
	}
}
