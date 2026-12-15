package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/philhealth-konsulta-claim-helper/internal/konsulta"
)

func aMember() konsulta.Member {
	return konsulta.Member{
		PIN: "01-234567890-1", FamilyName: "de la Cruz", GivenName: "María Josefa",
		Sex: "Female", BirthDate: konsulta.MustParseDate("1979-06-14"),
		RegisteredOn: konsulta.MustParseDate("2026-01-08"), PrivacyConsent: "recorded",
		Answers: map[string]string{"heightCm": "154"},
	}
}

func TestLookingAtAnEmptyRegisterLeavesNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	store.Read(func(l *konsulta.Ledger) {
		if len(l.Entries) != 0 {
			t.Fatalf("a new register holds %d entries", len(l.Entries))
		}
	})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the data file was created before anything was saved")
	}
}

func TestTheRegisterSurvivesBeingReopened(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	asOf := konsulta.MustParseDate("2026-03-04")

	member := aMember()
	saved, err := store.Append(konsulta.Entry{Kind: konsulta.EntryMember, Member: &member}, asOf)
	if err != nil {
		t.Fatal(err)
	}
	service := konsulta.Service{MemberRef: saved.Ref, Date: konsulta.MustParseDate("2026-03-02"),
		Category: "consultation", Description: "Follow-up consultation", Quantity: 1, Amount: 25000}
	if _, err := store.Append(konsulta.Entry{Kind: konsulta.EntryService, Service: &service}, asOf); err != nil {
		t.Fatal(err)
	}
	if err := store.SetFacility(konsulta.Facility{Name: "Santa Rosa Family Health Clinic"}); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(l *konsulta.Ledger) {
		if l.Facility.Name != "Santa Rosa Family Health Clinic" {
			t.Fatalf("facility = %q", l.Facility.Name)
		}
		if len(l.Entries) != 2 {
			t.Fatalf("%d entries came back", len(l.Entries))
		}
		member, ok := l.MemberOf(saved.Ref)
		if !ok {
			t.Fatal("the member did not come back")
		}
		// Exactly what was written, down to the separators in the PIN.
		if member.PIN != "01-234567890-1" || member.GivenName != "María Josefa" {
			t.Fatalf("the record came back as %q / %q", member.PIN, member.GivenName)
		}
		if member.Answers["heightCm"] != "154" {
			t.Fatalf("profiling answers came back as %v", member.Answers)
		}
		services := l.ServicesFor(saved.Ref)
		if len(services) != 1 || services[0].Live.Service.Amount != 25000 {
			t.Fatalf("the service came back as %+v", services)
		}
		if l.Entries[0].RecordedAt.IsZero() {
			t.Fatal("the timestamp did not survive")
		}
	})
}

func TestTheDataFileIsOwnerOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "records")
	path := filepath.Join(dir, "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	member := aMember()
	if _, err := store.Append(konsulta.Entry{Kind: konsulta.EntryMember, Member: &member},
		konsulta.MustParseDate("2026-03-04")); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("the data file is %o; a file of members' health data is 600", mode)
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if mode := dirInfo.Mode().Perm(); mode != 0o700 {
		t.Fatalf("the directory this tool created is %o; it holds health data", mode)
	}

	// The atomic write leaves nothing behind.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("a temporary file was left behind: %s", e.Name())
		}
	}
}

func TestABrokenDataFileIsReportedNotIgnored(t *testing.T) {
	dir := t.TempDir()

	path := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := OpenStore(path)
	if err == nil {
		t.Fatal("a corrupt register was opened as if it were fine")
	}
	if !strings.Contains(err.Error(), "not valid JSON") || !strings.Contains(err.Error(), "broken.json") {
		t.Fatalf("error = %q; it has to name the file", err)
	}

	// An empty file is a file nothing has been saved to yet, not a corrupt one.
	empty := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(empty); err != nil {
		t.Fatalf("an empty file: %v", err)
	}
}
