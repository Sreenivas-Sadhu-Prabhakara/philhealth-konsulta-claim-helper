package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/philhealth-konsulta-claim-helper/internal/konsulta"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
//
// Everything is same-origin: the interface is served out of the binary and
// talks to /api on the same loopback address. There is no other origin involved
// and no outbound request of any kind.
//
// There is deliberately no request log. A request log is the usual way a PIN
// ends up in a plain-text file that nobody thinks of as a medical record, and
// this tool is small enough not to need one.
type Server struct {
	store       *Store
	rulesMu     sync.RWMutex
	rules       *konsulta.Rules
	rulesSource string
	// rulesPath is the clinic's own requirement set file, empty when the
	// built-in set is in use.
	rulesPath string
	ui        fs.FS
	mux       *http.ServeMux
}

// builtInSource is how the built-in requirement set is named on screen.
const builtInSource = "built in"

// NewServer builds the router.
func NewServer(store *Store, rules *konsulta.Rules, rulesSource string, ui fs.FS) *Server {
	s := &Server{store: store, rules: rules, rulesSource: rulesSource, ui: ui, mux: http.NewServeMux()}
	if rulesSource != builtInSource {
		s.rulesPath = rulesSource
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	// Nothing here is cacheable: every response is somebody's health record.
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/member", s.handleMember)
	s.mux.HandleFunc("GET /api/claim", s.handleClaim)
	s.mux.HandleFunc("GET /api/claim/export", s.handleExport)
	s.mux.HandleFunc("GET /api/ledger", s.handleLedger)

	s.mux.HandleFunc("POST /api/member", s.handlePostMember)
	s.mux.HandleFunc("POST /api/service", s.handlePostService)
	s.mux.HandleFunc("POST /api/claim", s.handlePostClaim)
	s.mux.HandleFunc("POST /api/withdraw", s.handleWithdraw)
	s.mux.HandleFunc("PUT /api/facility", s.handlePutFacility)
	s.mux.HandleFunc("POST /api/rules/adopt", s.handleAdoptRules)
}

// ---------- reads ----------

type memberSummary struct {
	Ref            string        `json:"ref"`
	Name           string        `json:"name"`
	MaskedPIN      string        `json:"maskedPin"`
	BirthDate      konsulta.Date `json:"birthDate"`
	Age            int           `json:"age"`
	RegisteredOn   konsulta.Date `json:"registeredOn"`
	Services       int           `json:"services"`
	ProfileGaps    int           `json:"profileGaps"`
	ProfileAdvises int           `json:"profileAdvisories"`
	Corrections    int           `json:"corrections"`
}

type claimSummary struct {
	Ref          string            `json:"ref"`
	MemberRef    string            `json:"memberRef"`
	MemberName   string            `json:"memberName"`
	PeriodFrom   konsulta.Date     `json:"periodFrom"`
	PeriodTo     konsulta.Date     `json:"periodTo"`
	Services     int               `json:"services"`
	Total        konsulta.Centavos `json:"totalCentavos"`
	Complete     bool              `json:"complete"`
	Blocking     int               `json:"blockingFailed"`
	Unverified   int               `json:"blockingUnverified"`
	Withdrawn    bool              `json:"withdrawn"`
	CorrectionsN int               `json:"corrections"`
}

type stateResponse struct {
	Today       konsulta.Date      `json:"today"`
	DataFile    string             `json:"dataFile"`
	RulesSource string             `json:"rulesSource"`
	Rules       *konsulta.Rules    `json:"rules"`
	RuleCounts  konsulta.Counts    `json:"ruleCounts"`
	KnownFields []string           `json:"knownFields"`
	Facility    konsulta.Facility  `json:"facility"`
	Members     []memberSummary    `json:"members"`
	Claims      []claimSummary     `json:"claims"`
	Sources     []string           `json:"sources"`
	Package     packageDescription `json:"packageFormat"`
	// RulesBehind lists the built-in requirements the clinic's own
	// requirement set does not carry: empty with the built-in set.
	RulesBehind    []konsulta.Requirement `json:"rulesBehind"`
	ShippedVersion string                 `json:"shippedVersion"`
}

type packageDescription struct {
	Format  string `json:"format"`
	Version string `json:"version"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rules := s.currentRules()
	shipped, err := konsulta.DefaultRules()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := stateResponse{
		Today:          asOf,
		DataFile:       s.store.Path(),
		RulesSource:    s.rulesSource,
		Rules:          rules,
		RuleCounts:     rules.Summarise(),
		KnownFields:    konsulta.KnownFields,
		Members:        []memberSummary{},
		Claims:         []claimSummary{},
		Sources:        rules.Sources(),
		Package:        packageDescription{Format: konsulta.PackageFormat, Version: konsulta.PackageFormatVersion},
		RulesBehind:    rules.Behind(shipped),
		ShippedVersion: shipped.Version,
	}

	s.store.Read(func(l *konsulta.Ledger) {
		out.Facility = l.Facility
		for _, rec := range l.LiveRecords(konsulta.EntryMember) {
			member := *rec.Live.Member
			services := l.ServicesFor(rec.Ref)
			rendered := make([]konsulta.Service, 0, len(services))
			for _, sv := range services {
				rendered = append(rendered, *sv.Live.Service)
			}
			// A member's own record is checked against the requirements about
			// the member. Whether a claim holds a consultation is a question
			// about a claim, and it is asked where a claim is.
			report := konsulta.Validate(rules.WithoutServiceChecks(), member, rendered, asOf)
			out.Members = append(out.Members, memberSummary{
				Ref:            rec.Ref,
				Name:           member.DisplayName(),
				MaskedPIN:      member.MaskedPIN(),
				BirthDate:      member.BirthDate,
				Age:            konsulta.AgeOn(member.BirthDate, asOf),
				RegisteredOn:   member.RegisteredOn,
				Services:       len(services),
				ProfileGaps:    report.Counts.BlockingFailed,
				ProfileAdvises: report.Counts.AdvisoryFailed,
				Corrections:    len(rec.History) - 1,
			})
		}
		for _, rec := range l.Records(konsulta.EntryClaim) {
			summary := claimSummary{Ref: rec.Ref, Withdrawn: rec.Void, CorrectionsN: len(rec.History) - 1}
			if rec.Live.Claim != nil {
				claim := *rec.Live.Claim
				summary.MemberRef = claim.MemberRef
				summary.PeriodFrom = claim.PeriodFrom
				summary.PeriodTo = claim.PeriodTo
				summary.Services = len(claim.ServiceRefs)
				if member, ok := l.MemberOf(claim.MemberRef); ok {
					summary.MemberName = member.DisplayName()
				}
			}
			if !rec.Void {
				if report, err := konsulta.ValidateClaim(l, rules, rec.Ref, asOf); err == nil {
					summary.Complete = report.Complete
					summary.Blocking = report.Counts.BlockingFailed
					summary.Unverified = report.Counts.BlockingUnverified
					summary.Total = report.Total
				}
			}
			out.Claims = append(out.Claims, summary)
		}
	})
	writeJSON(w, http.StatusOK, out)
}

type serviceRow struct {
	Ref       string           `json:"ref"`
	EntryID   string           `json:"entryId"`
	Service   konsulta.Service `json:"service"`
	Withdrawn bool             `json:"withdrawn"`
}

type memberResponse struct {
	Ref       string            `json:"ref"`
	EntryID   string            `json:"entryId"`
	Member    konsulta.Member   `json:"member"`
	History   []entrySummary    `json:"history"`
	Services  []serviceRow      `json:"services"`
	Report    konsulta.Report   `json:"report"`
	Claimable []claimSummary    `json:"claims"`
	Facility  konsulta.Facility `json:"facility"`
}

func (s *Server) handleMember(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var out memberResponse
	var found bool
	s.store.Read(func(l *konsulta.Ledger) {
		rec, ok := l.Record(ref)
		if !ok || rec.Kind != konsulta.EntryMember || rec.Void {
			return
		}
		found = true
		member := *rec.Live.Member
		out.Ref = rec.Ref
		out.EntryID = rec.Live.ID
		out.Member = member
		out.Facility = l.Facility
		out.History = summariseEntries(l, rec.History)
		out.Services = []serviceRow{}
		out.Claimable = []claimSummary{}

		var rendered []konsulta.Service
		for _, sv := range l.ServicesFor(rec.Ref) {
			out.Services = append(out.Services, serviceRow{
				Ref: sv.Ref, EntryID: sv.Live.ID, Service: *sv.Live.Service, Withdrawn: sv.Void,
			})
			rendered = append(rendered, *sv.Live.Service)
		}
		out.Report = konsulta.Validate(s.currentRules().WithoutServiceChecks(), member, rendered, asOf)
		out.Report.MemberRef = rec.Ref

		for _, claimRec := range l.Records(konsulta.EntryClaim) {
			if claimRec.Live.Claim == nil || claimRec.Live.Claim.MemberRef != rec.Ref {
				continue
			}
			claim := *claimRec.Live.Claim
			out.Claimable = append(out.Claimable, claimSummary{
				Ref: claimRec.Ref, MemberRef: rec.Ref, MemberName: member.DisplayName(),
				PeriodFrom: claim.PeriodFrom, PeriodTo: claim.PeriodTo,
				Services: len(claim.ServiceRefs), Withdrawn: claimRec.Void,
			})
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("there is no member record %s on the register", ref))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type claimResponse struct {
	Ref        string            `json:"ref"`
	EntryID    string            `json:"entryId"`
	Claim      konsulta.Claim    `json:"claim"`
	MemberName string            `json:"memberName"`
	MaskedPIN  string            `json:"maskedPin"`
	Services   []serviceRow      `json:"services"`
	Report     konsulta.Report   `json:"report"`
	Total      konsulta.Centavos `json:"totalCentavos"`
	ExportName string            `json:"exportName"`
	History    []entrySummary    `json:"history"`
}

func (s *Server) handleClaim(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var out claimResponse
	var failure error
	s.store.Read(func(l *konsulta.Ledger) {
		rec, ok := l.Record(ref)
		if !ok || rec.Kind != konsulta.EntryClaim {
			failure = fmt.Errorf("there is no claim %s on the register", ref)
			return
		}
		report, err := konsulta.ValidateClaim(l, s.currentRules(), ref, asOf)
		if err != nil {
			failure = err
			return
		}
		claim := *rec.Live.Claim
		out.Ref = rec.Ref
		out.EntryID = rec.Live.ID
		out.Claim = claim
		out.Report = report
		out.Total = report.Total
		out.ExportName = konsulta.ExportName(rec.Ref, asOf)
		out.History = summariseEntries(l, rec.History)
		out.Services = []serviceRow{}
		if member, ok := l.MemberOf(claim.MemberRef); ok {
			out.MemberName = member.DisplayName()
			out.MaskedPIN = member.MaskedPIN()
		}
		for _, serviceRef := range claim.ServiceRefs {
			serviceRec, ok := l.Record(serviceRef)
			if !ok || serviceRec.Kind != konsulta.EntryService {
				continue
			}
			out.Services = append(out.Services, serviceRow{
				Ref: serviceRec.Ref, EntryID: serviceRec.Live.ID,
				Service: *serviceRec.Live.Service, Withdrawn: serviceRec.Void,
			})
		}
	})
	if failure != nil {
		writeError(w, http.StatusNotFound, failure)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var raw []byte
	var failure error
	s.store.Read(func(l *konsulta.Ledger) {
		pkg, err := konsulta.BuildPackage(l, s.currentRules(), ref, asOf)
		if err != nil {
			failure = err
			return
		}
		raw, failure = pkg.Encode()
	})
	if failure != nil {
		writeError(w, http.StatusBadRequest, failure)
		return
	}

	// The file name carries the claim's register reference and the date, and
	// no part of the member's identity.
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", konsulta.ExportName(ref, asOf)))
	_, _ = w.Write(raw)
}

// entrySummary is one line of the register's history as the interface shows it.
//
// It carries no payload. The trail is there to show what was changed, when and
// why; it does not need to repeat a member's PIN or profiling answers into a
// view that is mostly read over somebody's shoulder.
type entrySummary struct {
	ID         string             `json:"id"`
	Ref        string             `json:"ref"`
	Kind       konsulta.EntryKind `json:"kind"`
	RecordedAt string             `json:"recordedAt"`
	Corrects   string             `json:"corrects,omitempty"`
	Reason     string             `json:"reason,omitempty"`
	Withdrawn  bool               `json:"withdrawn,omitempty"`
	Subject    string             `json:"subject"`
}

func summariseEntries(l *konsulta.Ledger, entries []konsulta.Entry) []entrySummary {
	out := make([]entrySummary, 0, len(entries))
	for _, e := range entries {
		summary := entrySummary{
			ID: e.ID, Ref: e.Ref, Kind: e.Kind,
			RecordedAt: e.RecordedAt.Format("2006-01-02 15:04 MST"),
			Corrects:   e.Corrects, Reason: e.Reason, Withdrawn: e.Void,
		}
		switch {
		case e.Member != nil:
			summary.Subject = e.Member.DisplayName()
		case e.Service != nil:
			summary.Subject = fmt.Sprintf("%s · %s", e.Service.Date, e.Service.Description)
		case e.Claim != nil:
			summary.Subject = fmt.Sprintf("%s to %s", e.Claim.PeriodFrom, e.Claim.PeriodTo)
		default:
			// A withdrawal carries no payload of its own; it is named after
			// the record it withdrew.
			if rec, ok := l.Record(e.Ref); ok {
				switch {
				case rec.Live.Member != nil:
					summary.Subject = rec.Live.Member.DisplayName()
				case rec.Live.Service != nil:
					summary.Subject = fmt.Sprintf("%s · %s", rec.Live.Service.Date, rec.Live.Service.Description)
				case rec.Live.Claim != nil:
					summary.Subject = fmt.Sprintf("%s to %s", rec.Live.Claim.PeriodFrom, rec.Live.Claim.PeriodTo)
				}
			}
		}
		out = append(out, summary)
	}
	return out
}

func (s *Server) handleLedger(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Entries []entrySummary `json:"entries"`
	}{Entries: []entrySummary{}}
	s.store.Read(func(l *konsulta.Ledger) {
		out.Entries = summariseEntries(l, l.Entries)
	})
	writeJSON(w, http.StatusOK, out)
}

// ---------- writes ----------

type memberRequest struct {
	Member   konsulta.Member `json:"member"`
	Corrects string          `json:"corrects"`
	Reason   string          `json:"reason"`
}

func (s *Server) handlePostMember(w http.ResponseWriter, r *http.Request) {
	var in memberRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	member := in.Member
	s.appendEntry(w, konsulta.Entry{
		Kind: konsulta.EntryMember, Member: &member,
		Corrects: in.Corrects, Reason: in.Reason,
	}, asOf)
}

type serviceRequest struct {
	MemberRef   string        `json:"memberRef"`
	Date        konsulta.Date `json:"date"`
	Category    string        `json:"category"`
	Code        string        `json:"code"`
	Description string        `json:"description"`
	Quantity    int           `json:"quantity"`
	// Amount is pesos as the clinic typed them. It is parsed here, by the one
	// tested parser, so no arithmetic on money ever happens in the browser.
	Amount string `json:"amount"`
	Notes  string `json:"notes"`
	// Checks are the answers to the requirements made on each encounter,
	// keyed by requirement id.
	Checks   map[string]string `json:"checks"`
	Corrects string            `json:"corrects"`
	Reason   string            `json:"reason"`
}

func (s *Server) handlePostService(w http.ResponseWriter, r *http.Request) {
	var in serviceRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	amount, err := konsulta.ParseAmount(in.Amount)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rules := s.currentRules()
	if _, ok := rules.Category(in.Category); !ok {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a service category in this requirement set", in.Category))
		return
	}
	// An answer keyed to anything but a per-encounter requirement would sit
	// in the file and be read by nothing, so it is refused.
	for id := range in.Checks {
		if req, ok := rules.Find(id); !ok || !req.PerEncounter() {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a requirement checked on each encounter in this requirement set", id))
			return
		}
	}
	quantity := in.Quantity
	if quantity == 0 {
		quantity = 1
	}
	service := konsulta.Service{
		MemberRef: in.MemberRef, Date: in.Date, Category: in.Category, Code: in.Code,
		Description: in.Description, Quantity: quantity, Amount: amount, Notes: in.Notes,
		Checks: in.Checks,
	}
	s.appendEntry(w, konsulta.Entry{
		Kind: konsulta.EntryService, Service: &service,
		Corrects: in.Corrects, Reason: in.Reason,
	}, asOf)
}

type claimRequest struct {
	Claim    konsulta.Claim `json:"claim"`
	Corrects string         `json:"corrects"`
	Reason   string         `json:"reason"`
}

func (s *Server) handlePostClaim(w http.ResponseWriter, r *http.Request) {
	var in claimRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	claim := in.Claim
	s.appendEntry(w, konsulta.Entry{
		Kind: konsulta.EntryClaim, Claim: &claim,
		Corrects: in.Corrects, Reason: in.Reason,
	}, asOf)
}

type withdrawRequest struct {
	Ref    string `json:"ref"`
	Reason string `json:"reason"`
}

func (s *Server) handleWithdraw(w http.ResponseWriter, r *http.Request) {
	var in withdrawRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	var kind konsulta.EntryKind
	s.store.Read(func(l *konsulta.Ledger) {
		if rec, ok := l.Record(in.Ref); ok {
			kind = rec.Kind
		}
	})
	if kind == "" {
		writeError(w, http.StatusNotFound, fmt.Errorf("there is nothing on the register with the reference %s", in.Ref))
		return
	}
	s.appendEntry(w, konsulta.Entry{Kind: kind, Corrects: in.Ref, Reason: in.Reason, Void: true}, asOf)
}

// appendEntry resolves what a correction is correcting, appends, and answers
// with the entry as it was written.
func (s *Server) appendEntry(w http.ResponseWriter, entry konsulta.Entry, asOf konsulta.Date) {
	if entry.Corrects != "" {
		s.store.Read(func(l *konsulta.Ledger) {
			entry.Corrects = resolveHead(l, entry.Corrects)
		})
	}
	saved, err := s.store.Append(entry, asOf)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"id":   saved.ID,
		"ref":  saved.Ref,
		"kind": string(saved.Kind),
	})
}

// resolveHead turns a reference the interface holds — which may be the logical
// record reference rather than the id of its latest entry — into the entry id a
// correction has to name. The interface therefore never has to track entry ids
// through a chain of corrections, and two people correcting the same record
// still collide in the domain rather than forking it.
func resolveHead(l *konsulta.Ledger, ref string) string {
	rec, ok := l.Record(ref)
	if !ok || len(rec.History) == 0 {
		return ref
	}
	if ref != rec.Ref {
		for _, e := range rec.History {
			if e.ID == ref {
				// A specific entry id was named: leave it alone, so an
				// interface holding a view of the record from before somebody
				// else corrected it is refused rather than silently stacked on
				// top. The interface sends the live entry id for exactly this
				// reason, and the record reference only when it means "as it
				// now stands" — a withdrawal, say.
				return ref
			}
		}
	}
	return rec.History[len(rec.History)-1].ID
}

func (s *Server) handlePutFacility(w http.ResponseWriter, r *http.Request) {
	var in konsulta.Facility
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.SetFacility(in); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

// ---------- the requirement set ----------

func (s *Server) currentRules() *konsulta.Rules {
	s.rulesMu.RLock()
	defer s.rulesMu.RUnlock()
	return s.rules
}

// handleAdoptRules adds the built-in requirements the clinic's own file lacks
// to that file, when the clinic asks for it. The file as it was is kept beside
// it first; nothing already in it is changed; the new set is checked before it
// is written and is used only once the write has succeeded.
func (s *Server) handleAdoptRules(w http.ResponseWriter, r *http.Request) {
	if s.rulesPath == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the built-in requirement set is in use; there is nothing to update"))
		return
	}
	shipped, err := konsulta.DefaultRules()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	raw, err := os.ReadFile(s.rulesPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("could not read %s: %w", s.rulesPath, err))
		return
	}
	onDisk, err := konsulta.LoadRules(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%s: %w", s.rulesPath, err))
		return
	}
	missing := onDisk.Behind(shipped)
	if len(missing) == 0 {
		s.rules = onDisk
		writeJSON(w, http.StatusOK, map[string]any{"added": 0})
		return
	}
	updated, err := onDisk.WithAdded(missing)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	encoded, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	backup := s.rulesPath + ".before-" + time.Now().UTC().Format("20060102T150405Z")
	if err := os.WriteFile(backup, raw, 0o600); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("could not keep a copy of %s: %w", s.rulesPath, err))
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.rulesPath), ".rules-*.tmp")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	_, werr := tmp.Write(append(encoded, '\n'))
	cerr := tmp.Close()
	if werr == nil && cerr == nil {
		werr = os.Rename(tmp.Name(), s.rulesPath)
	}
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp.Name())
		writeError(w, http.StatusInternalServerError, fmt.Errorf("could not write %s: %v %v", s.rulesPath, werr, cerr))
		return
	}
	s.rules = updated
	ids := make([]string, 0, len(missing))
	for _, req := range missing {
		ids = append(ids, req.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": len(missing), "ids": ids, "backup": backup})
}

// ---------- plumbing ----------

// asOfParam reads the day being asked about. The interface normally leaves it
// off and gets today; a test, or somebody checking what a claim looked like on
// the day it was assembled, can set it.
func asOfParam(r *http.Request) (konsulta.Date, error) {
	raw := r.URL.Query().Get("asOf")
	if strings.TrimSpace(raw) == "" {
		return konsulta.Today(), nil
	}
	parsed, err := konsulta.ParseDate(raw)
	if err != nil {
		return konsulta.Date{}, err
	}
	if parsed.Zero() {
		return konsulta.Today(), nil
	}
	return parsed, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
