package konsulta

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// PackageFormat names this tool's own export format.
//
// It is this tool's format and nobody else's. PhilHealth's own submission
// mechanics — what file, what fields, through which portal — are PhilHealth's
// to specify, and inventing a layout and calling it theirs would be worse than
// useless to a clinic that then submitted it. So the export is an exact,
// complete copy of what the clinic entered, in an obvious shape, for its own
// records and for whoever assembles the real submission.
const (
	PackageFormat        = "openmsme.konsulta-claim-package"
	PackageFormatVersion = "1"

	packageDisclaimer = "This file is this tool's own export format. It is NOT a PhilHealth submission file and no part of it is a PhilHealth-specified layout. It is a complete copy of what this clinic entered, exported so that it can be checked, kept, or handed to whoever prepares the actual submission in PhilHealth's own form. The requirement set this package was checked against is this tool's working interpretation: verify it against PhilHealth Circulars 2025-0017 and 2026-0025 (YAKAP, formerly Konsulta). From 1 January 2027 PhilHealth takes each encounter's health data only through a PhilHealth-certified EMR, and that upload is the claim: this file is not accepted in its place."
)

// PackagedService is one service as claimed, with the register reference it
// came from so that the package can be traced back to the entries behind it.
type PackagedService struct {
	Ref     string  `json:"ref"`
	Service Service `json:"service"`
}

// Package is the exported claim package.
//
// It carries the record, the verdict and the entry trail together, because a
// claim package without the standing of the rules it was checked against
// invites somebody downstream to read "complete" as "approved".
type Package struct {
	Format        string    `json:"format"`
	FormatVersion string    `json:"formatVersion"`
	Disclaimer    string    `json:"disclaimer"`
	ExportedAt    time.Time `json:"exportedAt"`

	Facility Facility          `json:"facility"`
	ClaimRef string            `json:"claimRef"`
	Claim    Claim             `json:"claim"`
	Member   Member            `json:"member"`
	Services []PackagedService `json:"services"`
	Total    Centavos          `json:"totalCentavos"`

	Report Report `json:"completenessReport"`
	// Trail is every register entry behind this claim, in the order it was
	// appended, corrections and withdrawals included. It is what makes the
	// package self-describing: the reader can see that the member's name was
	// corrected on the fourth of December, and why.
	Trail []Entry `json:"entryTrail"`
}

// BuildPackage assembles the export for one claim on the register.
//
// Every value is copied across exactly as it is stored. Nothing is trimmed,
// re-cased, re-spaced or reformatted on the way out: a package whose member
// name or date of service differs from what was typed in is not an export of
// the record, it is an edit of it.
func BuildPackage(l *Ledger, rules *Rules, claimRef string, asOf Date) (*Package, error) {
	report, err := ValidateClaim(l, rules, claimRef, asOf)
	if err != nil {
		return nil, err
	}
	rec, _ := l.Record(claimRef)
	claim := *rec.Live.Claim
	member, _ := l.MemberOf(claim.MemberRef)

	out := &Package{
		Format:        PackageFormat,
		FormatVersion: PackageFormatVersion,
		Disclaimer:    packageDisclaimer,
		ExportedAt:    time.Now().UTC(),
		Facility:      l.Facility,
		ClaimRef:      claimRef,
		Claim:         claim,
		Member:        member,
		Services:      []PackagedService{},
		Report:        report,
		Trail:         []Entry{},
	}

	var amounts []Centavos
	for _, ref := range claim.ServiceRefs {
		serviceRec, ok := l.Record(ref)
		if !ok || serviceRec.Kind != EntryService || serviceRec.Void {
			continue
		}
		out.Services = append(out.Services, PackagedService{Ref: ref, Service: *serviceRec.Live.Service})
		amounts = append(amounts, serviceRec.Live.Service.Amount)
	}
	out.Total = SumAmounts(amounts)

	// The trail is the member's chain, every claimed service's chain, and the
	// claim's own chain, in the order they were appended to the register.
	wanted := map[string]bool{claim.MemberRef: true, claimRef: true}
	for _, ref := range claim.ServiceRefs {
		wanted[ref] = true
	}
	for _, e := range l.Entries {
		if wanted[e.Ref] {
			out.Trail = append(out.Trail, e)
		}
	}
	return out, nil
}

// Encode writes the package as indented JSON.
func (p *Package) Encode() ([]byte, error) {
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("could not encode the claim package: %w", err)
	}
	return append(raw, '\n'), nil
}

// ReadPackage reads a package back. It exists so that the round trip can be
// asserted rather than assumed: encode, read, encode again, and the bytes have
// to match.
func ReadPackage(raw []byte) (*Package, error) {
	var p Package
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&p); err != nil {
		return nil, fmt.Errorf("that is not a claim package this tool wrote: %w", err)
	}
	if p.Format != PackageFormat {
		return nil, fmt.Errorf("that file says its format is %q, not %q", p.Format, PackageFormat)
	}
	return &p, nil
}

// ExportName is the file name an exported package is offered under.
//
// It is built from the claim's register reference and the day of the export,
// and from nothing else. The member's PIN and the member's name are personal
// data and do not go into a file name: file names end up in download folders,
// in email subject lines, in shared drives and in backup listings, where they
// are read by people who were never meant to have the record itself.
func ExportName(claimRef string, on Date) string {
	ref := strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			return r
		default:
			return -1
		}
	}, claimRef)
	if ref == "" {
		ref = "claim"
	}
	if on.Zero() {
		return fmt.Sprintf("konsulta-claim-%s.json", ref)
	}
	return fmt.Sprintf("konsulta-claim-%s-%s.json", ref, on)
}
