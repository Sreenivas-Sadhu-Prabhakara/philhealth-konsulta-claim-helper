package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/philhealth-konsulta-claim-helper/internal/konsulta"
)

// Store keeps the claim register in memory and on disk in one plain JSON file.
//
// There is no database and no server anywhere else. The file sits wherever the
// clinic points -data at, so it can live in a folder that is already backed up,
// or on an encrypted volume, which is where a file holding members' PINs and
// profiling data belongs.
//
// Writes go to a temporary file in the same directory and are then renamed over
// the old one, so a crash, a full disk or a closed laptop leaves the previous
// good file intact rather than half of a new one. The file and the directory
// the tool creates for it are owner-only.
type Store struct {
	mu     sync.RWMutex
	path   string
	ledger *konsulta.Ledger
}

// OpenStore loads the data file, or starts an empty register if there is not
// one yet. It does not create the file until something is saved, so running the
// tool to look at it leaves nothing behind.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, ledger: konsulta.NewLedger()}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return s, nil
	}
	loaded := konsulta.NewLedger()
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON: %w", absolute, err)
	}
	loaded.Normalise()
	s.ledger = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the clinic always knows which file holds its members' records.
func (s *Store) Path() string { return s.path }

// Read runs fn against the register under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(l *konsulta.Ledger)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.ledger)
}

// Append adds one entry to the register and saves the file.
//
// This is the only write path for the register itself. The domain validates the
// entry against the register as it stands, and nothing is saved if it refuses,
// so a rejected entry leaves both memory and the file untouched.
func (s *Store) Append(entry konsulta.Entry, asOf konsulta.Date) (konsulta.Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	saved, err := s.ledger.Append(entry, asOf)
	if err != nil {
		return konsulta.Entry{}, err
	}
	if err := s.save(); err != nil {
		// The entry is in memory but not on disk. Taking it back out would be
		// the one edit of history this tool makes, so it stays and the error
		// goes to the clinic: the next successful save writes it.
		return saved, err
	}
	return saved, nil
}

// SetFacility replaces the facility details, which are settings rather than
// register entries: they are who is claiming, not what was claimed.
func (s *Store) SetFacility(facility konsulta.Facility) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ledger.Facility = facility
	return s.save()
}

// save writes the data file atomically: a temporary file in the same directory,
// flushed to disk, then renamed over the target.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.ledger, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the register: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	// Owner-only, because the directory this tool creates is going to hold a
	// file of members' PINs and health data.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
