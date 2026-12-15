# DigiMB — Digital Measurement Book

A measurement book that an auditor can follow. Record `nos × L × B × D` against each item of
the agreement; abstract the bill quantities by replaying the entries; seal completed pages;
verify a SHA-256 hash chain that names the exact entry if anything has been changed.

One binary, the Go standard library only, a plain JSON file on your own machine, and no
outbound network call of any kind.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)** — free,
single-purpose tools for micro and small businesses in India and the Philippines.

**Explainer:** <https://sreenivas-sadhu-prabhakara.github.io/digimb-digital-measurement-book/>

---

## What it does

A measurement book is where work becomes money: the quantity on its pages is the quantity
abstracted onto a running-account bill and paid against. Kept on paper it is slow to abstract
and easy for a checking officer to reject. Kept in a spreadsheet it is worse, for one reason —
a spreadsheet lets you change a figure that has already been billed and leaves no trace.

DigiMB keeps the one property that makes a measurement book worth anything: it cannot be
rewritten.

- **Append-only, properly.** No edit path and no delete path — not in the interface and not in
  the API behind it. Pages and entries are numbered from one without gaps and never reused. A
  sealed page takes nothing more. A correction is a **new entry** that names the record it
  supersedes and says why; both stay in the book, the superseded one shown struck through with
  its replacement named beside it.
- **Recording time and measurement date are separate fields.** *Measured on* is the day the
  work was measured and is yours to state; *written into the book* is the second the entry was
  recorded and is set by the tool, not by you. A back-dated entry is visible as exactly that.
- **Tamper-evident, because it is implemented.** Every record holds a `crypto/sha256` hash of
  the previous record's hash and of its own contents. **Verify the chain** re-walks the whole
  book and names the exact record — sequence number, page and entry — where it breaks. Proved
  by tests that mutate a *serialised* record on disk.
- **The abstract is replayed, never stored.** Every abstracted quantity is worked out again
  from the entries each time it is asked for, and carries the records that made it. It can be
  taken **as at any record in the book**, so a quantity already billed is reproduced exactly,
  months later, after any number of corrections.
- **An unmeasured item reads "no measurements recorded"** — in those words, on screen and in
  every export. Never `0.000000`. A nought is a measurement of nothing; the absence of a
  measurement is the absence of a claim, and on a page that becomes a bill the two must not
  look alike.

## Who it's for

PWD and CPWD contractors and their site engineers: the junior engineer who records the
measurements, the person who abstracts them for an RA bill, and the contractor who has to
answer a checking officer's question about where a quantity came from.

Equally for a small contractor running two or three works at once — one book per work, one
file per book.

## The rules it implements

| What | How this tool handles it |
|---|---|
| **Measurement Book — the record itself** | A real departmental record. For CPWD works its form, custody and recording rules are prescribed by the **CPWD Works Manual**; for a State PWD work, by that State's own PWD manual or code. **This tool reproduces neither.** |
| **The page and export layout** | **DigiMB's own working layout, not a prescribed departmental form.** We could not source a current prescribed field layout, so we did not guess one. Check it against your own division's current requirement before an export goes in front of an auditor. The layout lives in exactly one file: `internal/mb/export.go`. The same notice is printed in the interface and at the top of every CSV. |
| **Clause numbers, form numbers, retention periods** | **None are quoted.** We could not attribute any with confidence, so the tool asserts none. |
| **Append-only and corrections** | Gap-free page and entry numbering, never reused; sealed pages immutable; a correction is a new entry superseding the original, visibly marked; totals derived by replay, never stored. |
| **Rates, amounts, bills** | **Out of scope.** This tool records quantities and prices nothing. |

No figure in this tool is a statutory rate, threshold or deadline, so there is nothing here to
go out of date with a notification — only the layout, which is disclaimed above.

## The arithmetic, and the precision

No figure passes through a binary floating-point number at any point. A quantity here becomes
money, and `0.1 + 0.2` must not be `0.30000000000000004` anywhere on that path.

| Figure | Recorded as | Held as |
|---|---|---|
| Dimensions (L, B, D) | metres to exactly **3** decimal places | whole **millimetres**, as an integer |
| Nos | a whole number, at least 1 | an integer |
| Quantity | the item's unit to exactly **6** decimal places | whole **millionths of the unit**, as an integer |
| Quantity for a bill | the same figure to **2** places | derived for display; the exact figure is always shown beside it |

- **Three places for a dimension, not two**, because a layer thickness is routinely 75 mm or
  150 mm and two places cannot write either.
- **More than three places is refused, not rounded.** `2.3456 m` is a question — 2.346 or
  2.345? — and the tool will not answer it for you in a book that cannot afterwards be edited.
- **A dimension of zero is refused.** A zero length is a field left at nought, not a
  measurement. Work that was not measured is recorded by not making an entry.
- **Rounding happens once, and only for volumes.** Areas, lengths and counts convert exactly.
  A volume divides by a thousand on the way to millionths of a cubic metre, and that one
  division rounds **half-up away from zero**, at the moment the entry is written. Nothing
  rounds again: an abstract is the sum of the entry quantities exactly as printed in the book,
  so the page total and the abstract agree to the last place.
- A line whose product would overflow 64-bit arithmetic is **refused**, not silently wrapped.

Units: `cum` (nos × L × B × D), `sqm` (nos × L × B), `rm` (nos × L), `nos` (nos). An item's
unit is frozen the moment anything is measured against it, and an entry always takes its
item's unit, so two units can never appear under one item.

## Tamper evidence: what is caught, and what is not

**Caught, each proved by a test that edits a stored record:**

1. Any field of any record altered — a depth raised on a sealed page, a quantity edited without
   touching the dimensions, a date moved, an item code swapped.
2. Records reordered, or a previous hash rewritten.
3. A record taken out of the middle of the book.
4. A sealed page that has gained or lost a line, or whose total has drifted — a page seal
   records the line count and the page total as recorded, and verification re-derives both.
   This is caught even in a book whose every hash has been recomputed from scratch.
5. Entry numbering on a page that skips or repeats.

**Not caught by the chain alone:**

- **Records removed from the end of the book.**
- **A whole book re-written from the first record.**

Both leave a chain that is internally consistent. There is a test in this repository that pins
that hole open so it cannot quietly be claimed shut.

**What defends against them** is an anchor kept *outside* this tool. The tool prints the
book's **fingerprint** (the head hash) and the record count after every entry, after every page
seal, at startup, and at the top of every export. **Write the fingerprint and the record count
on the signed page, in the site diary, or in an e-mail to the engineer each time you seal a
page.** A fingerprint recorded elsewhere makes both attacks visible at once.

There is no secret key, and adding one would not help: it would sit in the same file as the
records.

## Install and run

Go 1.25 or later. No dependencies outside the standard library.

```sh
git clone https://github.com/Sreenivas-Sadhu-Prabhakara/digimb-digital-measurement-book.git
cd digimb-digital-measurement-book

go build -o digimb .
./digimb                              # then open http://127.0.0.1:8080/

# or run from source
go run .

# a different port or data file
./digimb -addr 127.0.0.1:8299 -data ~/mb-118.json
```

It binds to the loopback address, so it is not reachable from your network unless you
deliberately change `-addr`.

The checks:

```sh
gofmt -l .      # must print nothing
go vet ./...
go test ./...
```

### Using it

1. **Items & work** — the heading (name of work, agreement number, division, MB number) and the
   agreement's schedule of quantities: a code, a description and a unit for each item.
2. **Record a measurement** — the form shows only the dimension boxes the item's unit uses, and
   the formula it is applying, above the button.
3. **The book** — every record page by page. Seal a page when it is full, and note the
   fingerprint it prints.
4. **Abstract** — quantities replayed from the entries, with CSV exports. **Trace a quantity**
   shows the entries behind any figure.
5. **Verify the chain** — re-walk it whenever you like, and before you hand anything over.

## Feeding a running-account bill

DigiMB produces quantities and prices nothing. The companion tool that makes the bill is:

**RAbill — Running-Account Bill Generator**
<https://sreenivas-sadhu-prabhakara.github.io/rabill-running-account-bill-generator/>

**This is an export, not a connection.** DigiMB writes a CSV — item code, description, unit,
the exact quantity, the two-place quantity for a bill, and the record numbers behind each one —
which you carry across and open. Nothing in DigiMB talks to RAbill or to any other system, and
it makes no outbound network call of any kind.

Four exports, all CSV, all carrying the layout notice and the book's fingerprint at the top:
`measurement-book.csv` (the book as recorded), `abstract.csv`, `ra-quantities.csv` and
`trace.csv` (every entry behind every figure).

## What it stores, and who can read it

One JSON file, at the path given by `-data`, printed at startup and shown in the interface. It
holds the work heading, the items and every record — no drawings, no photographs, no scans.

It is written with **owner-only permissions (0600)** and written atomically: a temporary file
in the same directory, flushed, then renamed into place, so an interrupted write cannot corrupt
what you already had. Back it up by copying that one file.

**Who can read it:** the user account that owns the file, and anyone with administrative access
to the machine or to a backup of it. That file *is* the book, and anyone who can write to it
can edit a record by hand — which is what the chain is for. A book that does not verify still
opens, because refusing to open it would hide the evidence rather than show it; the tool
reports it on the command line and at the top of every screen until it is dealt with.

Nothing leaves your machine. The interface is embedded in the binary, the tool binds to
loopback, and it makes no outbound network call of any kind — no account, no telemetry, no
analytics, no update check, no third-party script or font.

## Scope and accuracy — what it does NOT do

- **It does not price anything.** No rates, no amounts, no bill. Quantities only.
- **It is not connected to anything** — not to a department system, not to RAbill, not to a
  portal. The exports are files you carry.
- **It does not reproduce a prescribed departmental form**, and says so on every screen and in
  every export. Check the layout against your own division before presenting it.
- **It quotes no clause number, form number or retention period.** None could be attributed
  with confidence, so none is asserted.
- **It does not hold signatures, approvals or a checking officer's test-check.** A page seal
  records that the page was closed, and when. It is not an approval and does not claim to be.
- **It does not record weight items.** Steel by weight comes off a bar bending schedule — see
  RebarCalc in this catalogue. This book records the four dimensional units.
- **It is not a document vault.** No drawings, photographs or scans.
- **It knows only what you typed.** An entry nobody made cannot appear, and a dimension typed
  wrongly stays wrong — it can only be superseded, never corrected in place.
- **It cannot make anyone compliant, and it is not legal advice.** It records measurements.
  What your division will accept is your division's to say.

## Repository layout

```
main.go                     flags, startup, the chain state printed before anything else
server.go                   stdlib net/http JSON API + the embedded interface
store.go                    one JSON file, atomic write, 0600
internal/mb/quantity.go     exact decimals: parsing, rounding, formatting, overflow
internal/mb/units.go        the four units and which of nos, L, B, D each one takes
internal/mb/record.go       the record, its canonical form, and the hash
internal/mb/ledger.go       the book: append, seal, pages, every validation
internal/mb/chain.go        verify — and the notice about what it cannot see
internal/mb/abstract.go     the replay, and the trace behind every figure
internal/mb/export.go       THE LAYOUT — every export column, in one file
web/                        the local interface
docs/                       the GitHub Pages explainer
```

## Licence

MIT. See [LICENSE](LICENSE).
