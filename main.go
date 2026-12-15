// Command digimb-digital-measurement-book keeps a Measurement Book the way an
// auditor needs one kept: every measurement written once, numbered, never
// edited and never deleted, chained so that a changed record is reported, and
// abstracted into bill quantities that are worked out again from the entries
// each time rather than stored beside them.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything in
// a plain JSON file on the same machine. It makes no outbound network
// connection of any kind: no telemetry, no update check, and no link to any
// department system or billing system.
//
// The layout of the pages and the exports is this tool's own working layout.
// It is not a prescribed departmental form — see mb.LayoutNotice.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/digimb-digital-measurement-book/internal/mb"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./digimb-digital-measurement-book-data.json", "path to the local data file — this file is the book")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("digimb: %v", err)
	}
}

func run(addr, data string) error {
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
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("DigiMB — digital Measurement Book")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")

	// The state of the chain is the first thing the operator is told, every
	// time, before they write anything into the book.
	var result mb.Verification
	store.Read(func(b *mb.Book) { result = b.Verify() })
	if result.OK {
		out.Printf("  chain     %d records verify; fingerprint %s", result.Records, result.Head)
	} else {
		out.Printf("  CHAIN DOES NOT VERIFY — %d problem(s):", len(result.Problems))
		for _, problem := range result.Problems {
			out.Printf("    record %d: %s", problem.Seq, problem.Why)
		}
	}

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
