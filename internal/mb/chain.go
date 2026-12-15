package mb

import "fmt"

// Problem is one thing wrong with the chain, naming exactly where.
type Problem struct {
	Seq   int    `json:"seq"`   // the record it was found at; 0 when the book as a whole is at fault
	Page  int    `json:"page"`  //
	Entry int    `json:"entry"` //
	What  string `json:"what"`  // a one-word class, for the interface
	Why   string `json:"why"`   // the sentence a person reads
}

// Verification is the answer the verify operation gives.
type Verification struct {
	OK       bool      `json:"ok"`
	Records  int       `json:"records"`
	Head     string    `json:"head"`
	Problems []Problem `json:"problems"`
	// Unprotected names, in plain words, the one thing a hash chain with no
	// outside anchor cannot see. It is returned on every verification, pass or
	// fail, because an operator who is told "verified" and not told this has
	// been told something misleading.
	Unprotected string `json:"unprotected"`
}

// UnprotectedNotice is the honest limit of this chain. It is a constant so the
// interface, the README and the explainer all say the same sentence.
const UnprotectedNotice = "A hash chain detects a record that has been changed, moved or taken out of the middle of the book. " +
	"It cannot by itself detect records removed from the END of the book, or a whole book re-written from the first record: " +
	"both leave a chain that is internally consistent. What defends against those is an anchor kept outside this tool — " +
	"note the book's fingerprint (the head hash) and the record count on the signed page, in the site diary, or in an e-mail to " +
	"the engineer each time you seal a page. A head hash recorded elsewhere makes both attacks visible immediately. " +
	"There is no secret key in this tool, and adding one would not help: it would sit in the same file as the records."

// Verify re-walks the whole chain and reports the first thing wrong at each
// record it can see, by sequence number, page and entry.
//
// Five classes of tampering are caught:
//
//   - any field of any record altered — the record's own hash no longer matches
//     its content;
//   - records reordered, or a previous hash edited — the link no longer matches
//     the record before it;
//   - a record taken out of the middle — the sequence numbers skip, and the
//     link breaks at the record that followed it;
//   - a page seal that no longer matches its page — the attested line count or
//     total has drifted from what is on the page;
//   - entry numbering on a page that skips or repeats.
//
// What it cannot catch is in UnprotectedNotice, and is reported with every
// answer.
func (b *Book) Verify() Verification {
	out := Verification{
		OK:          true,
		Records:     len(b.Records),
		Head:        b.Head(),
		Problems:    []Problem{},
		Unprotected: UnprotectedNotice,
	}

	prevHash := GenesisHash
	entriesSeen := map[int]int{} // page -> highest entry number seen

	for index, record := range b.Records {
		expectedSeq := index + 1
		if record.Seq != expectedSeq {
			out.add(Problem{
				Seq: expectedSeq, Page: record.Page, Entry: record.Entry, What: "sequence",
				Why: fmt.Sprintf("the record in position %d is numbered %d — a record has been removed from the middle of the book, or the numbering has been edited", expectedSeq, record.Seq),
			})
			// Numbering is the spine of everything below; stop here rather
			// than report a cascade of consequences as separate faults.
			return out
		}

		if record.PrevHash != prevHash {
			out.add(Problem{
				Seq: record.Seq, Page: record.Page, Entry: record.Entry, What: "link",
				Why: fmt.Sprintf("record %d does not follow record %d: it carries a previous-hash of %s where the book has %s", record.Seq, record.Seq-1, short(record.PrevHash), short(prevHash)),
			})
			return out
		}

		if want := ComputeHash(record.PrevHash, record); want != record.Hash {
			out.add(Problem{
				Seq: record.Seq, Page: record.Page, Entry: record.Entry, What: "content",
				Why: fmt.Sprintf("%s has been changed since it was written: its content hashes to %s but the book stores %s", describe(record), short(want), short(record.Hash)),
			})
			return out
		}

		if record.Kind != KindSeal {
			want := entriesSeen[record.Page] + 1
			if record.Entry != want {
				out.add(Problem{
					Seq: record.Seq, Page: record.Page, Entry: record.Entry, What: "numbering",
					Why: fmt.Sprintf("page %d jumps to entry %d where entry %d was expected; entry numbers on a page run from 1 without gaps and are never reused", record.Page, record.Entry, want),
				})
			}
			if record.Entry > entriesSeen[record.Page] {
				entriesSeen[record.Page] = record.Entry
			}
		}

		prevHash = record.Hash
	}

	// Every seal must still match the page it closed.
	for _, record := range b.Records {
		if record.Kind != KindSeal {
			continue
		}
		entries := b.pageEntryCount(record.Page)
		total, err := b.pageTotal(record.Page)
		if err != nil {
			out.add(Problem{Seq: record.Seq, Page: record.Page, What: "total", Why: err.Error()})
			continue
		}
		if entries != record.SealEntries || total != record.SealTotalMicro {
			out.add(Problem{
				Seq: record.Seq, Page: record.Page, What: "seal",
				Why: fmt.Sprintf("the seal on page %d attests %d entries totalling %s, but the page now holds %d entries totalling %s",
					record.Page, record.SealEntries, FormatMicro(record.SealTotalMicro), entries, FormatMicro(total)),
			})
		}
	}

	return out
}

func (v *Verification) add(p Problem) {
	v.OK = false
	v.Problems = append(v.Problems, p)
}

func describe(r Record) string {
	if r.Kind == KindSeal {
		return fmt.Sprintf("the seal on page %d", r.Page)
	}
	return fmt.Sprintf("entry %d on page %d", r.Entry, r.Page)
}

func short(hash string) string {
	if len(hash) <= 12 {
		return hash
	}
	return hash[:12] + "…"
}
