package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/digimb-digital-measurement-book/internal/mb"
)

func TestOpenStoreOnAMissingFileLeavesNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("opening the tool created the data file before anything was recorded")
	}
	store.Read(func(b *mb.Book) {
		if len(b.Records) != 0 || b.Head() != mb.GenesisHash {
			t.Fatal("a new book is not empty")
		}
	})
}

func TestWriteSavesAtomicallyAndReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := store.Write(func(b *mb.Book) error {
		if _, err := b.AddItem("1.1", "Earthwork in excavation", "cum"); err != nil {
			return err
		}
		_, err := b.Append(mb.Draft{
			Kind: mb.KindMeasurement, ItemCode: "1.1", Nos: "1",
			L: "10.000", B: "1.200", D: "1.500", MeasuredOn: "2026-03-04",
		}, time.Now())
		return err
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("the data file is %v, want 0600 — it is somebody's record of money owed", mode)
	}
	// No temporary file is left beside it.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("the directory holds %d files, want only the data file", len(entries))
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore after a write: %v", err)
	}
	reopened.Read(func(b *mb.Book) {
		if len(b.Records) != 1 || b.Records[0].QtyMicro != 18_000_000 {
			t.Fatalf("the reloaded book reads %+v", b.Records)
		}
		if result := b.Verify(); !result.OK {
			t.Fatalf("the reloaded book does not verify: %+v", result.Problems)
		}
	})
}

func TestARefusedWriteLeavesTheBookAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := store.Write(func(b *mb.Book) error {
		_, err := b.AddItem("1.1", "Earthwork in excavation", "cum")
		return err
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	// A line with no depth against a volume item.
	if err := store.Write(func(b *mb.Book) error {
		_, err := b.Append(mb.Draft{Kind: mb.KindMeasurement, ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", MeasuredOn: "2026-03-04"}, time.Now())
		return err
	}); err == nil {
		t.Fatal("a line with no depth was accepted")
	}
	store.Read(func(b *mb.Book) {
		if len(b.Records) != 0 {
			t.Fatalf("a refused entry still reached the book: %+v", b.Records)
		}
	})
}

func TestABrokenDataFileIsRefusedLoudly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a data file that is not JSON opened as an empty book, which would silently lose it")
	}
}
