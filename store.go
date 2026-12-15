package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/digimb-digital-measurement-book/internal/mb"
)

// Store keeps the measurement book in memory and on disk in one plain JSON
// file.
//
// There is no database and no server. The file sits wherever the operator
// points -data at, so it can live in a folder that is already backed up.
// Writes go to a temporary file in the same directory and are then renamed over
// the old one, so a crash, a full disk or a closed laptop leaves the previous
// good file intact rather than half of a new one.
//
// The file is the book. Anybody with the file can read it, and anybody with
// write access to it can edit a record by hand — which is exactly what the hash
// chain is for: an edited record is reported by the verify operation, naming
// the entry. See mb.UnprotectedNotice for what that does and does not cover.
type Store struct {
	mu   sync.RWMutex
	path string
	book *mb.Book
}

// OpenStore loads the data file, or starts an empty book if there is not one
// yet. It does not create the file until something is recorded, so running the
// tool to look at it leaves nothing behind.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, book: mb.New()}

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
	loaded := mb.New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON: %w", absolute, err)
	}
	loaded.Normalise()
	s.book = loaded

	// A book that does not verify still opens — refusing to open it would hide
	// the evidence rather than show it — but the operator is told at once, on
	// the command line and at the top of the interface.
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the operator always knows which book they are writing in.
func (s *Store) Path() string { return s.path }

// Read runs fn against the book under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(b *mb.Book)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.book)
}

// Write runs fn against the book under a write lock and saves the file if fn
// succeeds. Nothing is saved if fn fails, and the domain validates an entry
// before it appends it, so a refused entry leaves memory untouched too.
//
// If the save fails, the appended record is rolled back out of memory: a record
// that is in the running program but not in the file would make the running
// program and the book disagree, and the book is the one that matters.
func (s *Store) Write(fn func(b *mb.Book) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.book.Records)
	if err := fn(s.book); err != nil {
		return err
	}
	if err := s.save(); err != nil {
		if len(s.book.Records) > before {
			s.book.Records = s.book.Records[:before]
		}
		return err
	}
	return nil
}

// save writes the data file atomically: a temporary file in the same
// directory, flushed to disk, then renamed over the target.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.book, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the book: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// The book is somebody's record of work done and money owed. It is
	// readable by its owner and nobody else.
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
