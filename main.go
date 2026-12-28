// Command philhealth-konsulta-claim-helper keeps a PhilHealth YAKAP (formerly
// Konsulta) clinic's member registrations, profiling data and rendered services in one
// append-only local register, checks a claim package for completeness against
// an editable requirement set, and exports exactly what was entered.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything in
// a plain JSON file on the same machine. It makes no outbound network
// connection of any kind: no telemetry, no update check, and no connection to
// PhilHealth or to any other system.
//
// What it is not: it is not connected to PhilHealth, it submits nothing, and
// the requirement set it checks against is this tool's working interpretation
// of the YAKAP package rather than a copy of any PhilHealth issuance. Every
// requirement says, wherever it appears, whether an instrument is quoted
// against it or whether it is an assumption. From 1 January 2027 the claim is
// the upload of each encounter's data through a PhilHealth-certified EMR
// (Circular 2026-0025); this tool's export is not that. Verify the set against
// PhilHealth Circulars 2025-0017 and 2026-0025 before relying on it.
//
// The register holds members' PhilHealth Identification Numbers and profiling
// data, which is personal information about a person's health. Nothing about it
// is logged, and nothing about it goes into a file name.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"embed"

	"github.com/sreenivas-sadhu-prabhakara/philhealth-konsulta-claim-helper/internal/konsulta"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./philhealth-konsulta-claim-helper-data.json", "path to the local data file")
	rules := flag.String("rules", "", "path to your own requirement set; the built-in one is used when this is empty")
	flag.Parse()

	if err := run(*addr, *data, *rules); err != nil {
		log.Fatalf("philhealth-konsulta-claim-helper: %v", err)
	}
}

func run(addr, data, rulesPath string) error {
	rules, source, err := loadRules(rulesPath)
	if err != nil {
		return err
	}

	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, rules, source, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	counts := rules.Summarise()
	out := log.New(os.Stdout, "", 0)
	out.Printf("PhilHealth YAKAP (formerly Konsulta) claim helper")
	out.Printf("  open       http://%s", listener.Addr().String())
	out.Printf("  data file  %s", store.Path())
	out.Printf("  rules      %s — %d requirements, %d quoting an instrument, %d unverified",
		source, counts.Total, counts.Cited, counts.Unverified)
	out.Printf("  offline    nothing is sent anywhere; stop with Ctrl-C")
	out.Printf("  note       the requirement set is this tool's working interpretation of the YAKAP")
	out.Printf("             package. Verify it against PhilHealth Circulars 2025-0017 and 2026-0025.")
	if behind := rulesBehind(rules); len(behind) > 0 {
		out.Printf("  WARNING    your requirement set lacks %d requirement(s) the built-in set has; open the app to add them", len(behind))
	}

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// rulesBehind lists the built-in requirements a clinic's own set lacks.
func rulesBehind(rules *konsulta.Rules) []konsulta.Requirement {
	shipped, err := konsulta.DefaultRules()
	if err != nil {
		return nil
	}
	return rules.Behind(shipped)
}

// loadRules reads the requirement set: the clinic's own file if one was given,
// otherwise the one built into the binary. A file that is given and cannot be
// loaded is a refusal to start, not a quiet fall back to the built-in set — a
// clinic that edited its rules and then saw the defaults would have no way of
// knowing which set its verdicts came from.
func loadRules(path string) (*konsulta.Rules, string, error) {
	if path == "" {
		rules, err := konsulta.DefaultRules()
		if err != nil {
			return nil, "", fmt.Errorf("the built-in requirement set is broken: %w", err)
		}
		return rules, builtInSource, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("could not read the requirement set %s: %w", path, err)
	}
	rules, err := konsulta.LoadRules(raw)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", path, err)
	}
	return rules, path, nil
}
