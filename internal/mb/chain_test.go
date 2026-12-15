package mb

import (
	"encoding/json"
	"strings"
	"testing"
)

// sealedBook is five entries over two pages, the first page sealed: enough to
// tamper with in several different places.
func sealedBook(t *testing.T) *Book {
	t.Helper()
	b := bookWithItems(t)
	measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", D: "1.500", Location: "Ch. 0 to 10, LHS"}, 1)
	measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", D: "1.500", Location: "Ch. 10 to 20, LHS"}, 2)
	measure(t, b, Draft{ItemCode: "2.1", Nos: "4", L: "1.500", B: "1.500", D: "0.300", Location: "Footings F1 to F4"}, 3)
	if _, err := b.Seal(1, at(4)); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	measure(t, b, Draft{ItemCode: "3.1", Nos: "1", L: "10.000", B: "2.700", Location: "Room 4, north wall"}, 5)
	return b
}

// roundTrip saves and reloads the book the way the data file does, so a test
// tampers with a serialised record rather than with a struct in memory.
func roundTrip(t *testing.T, b *Book, mutate func(raw []byte) []byte) *Book {
	t.Helper()
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if mutate != nil {
		raw = mutate(raw)
	}
	loaded := New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	loaded.Normalise()
	return loaded
}

func TestVerifyPassesOnAnUntouchedBook(t *testing.T) {
	b := roundTrip(t, sealedBook(t), nil)
	result := b.Verify()
	if !result.OK {
		t.Fatalf("Verify on an untouched book: %+v", result.Problems)
	}
	if result.Records != 5 || result.Head != b.Records[4].Hash {
		t.Fatalf("Verify = %d records, head %s", result.Records, short(result.Head))
	}
	if result.Unprotected == "" || !strings.Contains(result.Unprotected, "END") {
		t.Fatal("a passing verification must still state what the chain cannot see")
	}
	// Verification is a pure read: it must not change the book.
	if again := b.Verify(); !again.OK || again.Head != result.Head {
		t.Fatal("verifying twice gave two answers")
	}
}

// This is the test that earns the words "tamper-evident": a stored entry is
// changed in the serialised file, and the verification names the exact entry.
func TestVerifyNamesTheEntryThatWasChanged(t *testing.T) {
	cases := []struct {
		name    string
		from    string
		to      string
		wantSeq int
		what    string
	}{
		{
			name: "a depth quietly increased on a sealed page",
			from: `"dmm":1500`, to: `"dmm":1800`,
			wantSeq: 1, what: "content",
		},
		{
			name: "a quantity raised without touching the dimensions",
			from: `"qtyMicro":2700000`, to: `"qtyMicro":3700000`,
			wantSeq: 3, what: "content",
		},
		{
			name: "a measurement date moved",
			from: `"measuredOn":"2026-03-04"`, to: `"measuredOn":"2026-02-04"`,
			wantSeq: 1, what: "content",
		},
		{
			name: "a location reworded",
			from: `"location":"Footings F1 to F4"`, to: `"location":"Footings F1 to F8"`,
			wantSeq: 3, what: "content",
		},
		{
			name: "an item code swapped so the quantity lands elsewhere",
			from: `"itemCode":"2.1"`, to: `"itemCode":"1.1"`,
			wantSeq: 3, what: "content",
		},
		{
			name: "a page seal's attested total raised",
			from: `"sealTotalMicro":38700000`, to: `"sealTotalMicro":48700000`,
			wantSeq: 4, what: "content",
		},
		{
			name: "a link rewritten to hide a swap",
			from: `"prevHash"`, to: `"prevHashX"`,
			wantSeq: 1, what: "link",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tampered := roundTrip(t, sealedBook(t), func(raw []byte) []byte {
				out := strings.Replace(string(raw), tc.from, tc.to, 1)
				if out == string(raw) {
					t.Fatalf("the fixture does not contain %s", tc.from)
				}
				return []byte(out)
			})
			result := tampered.Verify()
			if result.OK {
				t.Fatal("Verify passed a book that had been changed")
			}
			first := result.Problems[0]
			if first.Seq != tc.wantSeq {
				t.Fatalf("Verify blames record %d (%s), want record %d", first.Seq, first.Why, tc.wantSeq)
			}
			if first.What != tc.what {
				t.Fatalf("Verify classed it as %q, want %q — %s", first.What, tc.what, first.Why)
			}
			if first.Why == "" {
				t.Fatal("Verify gave no sentence a person could read")
			}
		})
	}
}

func TestVerifyCatchesARecordTakenOutOfTheMiddle(t *testing.T) {
	b := sealedBook(t)
	cut := New()
	cut.Work, cut.Items = b.Work, b.Items
	cut.Records = append(cut.Records, b.Records[0], b.Records[2], b.Records[3], b.Records[4])
	cut.Normalise()

	result := cut.Verify()
	if result.OK {
		t.Fatal("Verify passed a book with a record removed from the middle")
	}
	if result.Problems[0].Seq != 2 || result.Problems[0].What != "sequence" {
		t.Fatalf("Verify = %+v, want a sequence fault at record 2", result.Problems[0])
	}
}

func TestVerifyCatchesASealThatNoLongerMatchesItsPage(t *testing.T) {
	// Re-chain a book whose page 1 gained an extra entry after it was sealed.
	// Every hash is recomputed, so only the seal's own attestation gives it
	// away — which is what a seal is for.
	b := sealedBook(t)
	forged := New()
	forged.Work, forged.Items = b.Work, b.Items
	extra := b.Records[0]
	extra.Entry = 4
	extra.Location = "Ch. 20 to 30, LHS — inserted after the page was sealed"
	forged.Records = append(forged.Records, b.Records[0], b.Records[1], b.Records[2], extra, b.Records[3], b.Records[4])
	prev := GenesisHash
	for i := range forged.Records {
		forged.Records[i].Seq = i + 1
		forged.Records[i].PrevHash = prev
		forged.Records[i].Hash = ComputeHash(prev, forged.Records[i])
		prev = forged.Records[i].Hash
	}
	forged.Normalise()

	result := forged.Verify()
	if result.OK {
		t.Fatal("Verify passed a sealed page that had grown an extra entry")
	}
	found := false
	for _, problem := range result.Problems {
		if problem.What == "seal" && problem.Page == 1 {
			found = true
			if !strings.Contains(problem.Why, "attests") {
				t.Fatalf("the seal fault does not say what it attested: %s", problem.Why)
			}
		}
	}
	if !found {
		t.Fatalf("Verify = %+v, want a seal fault on page 1", result.Problems)
	}
}

func TestVerifyCatchesEntryNumberingThatSkips(t *testing.T) {
	b := sealedBook(t)
	forged := New()
	forged.Work, forged.Items = b.Work, b.Items
	forged.Records = append(forged.Records, b.Records...)
	forged.Records[1].Entry = 3 // page 1 would read 1, 3, 3
	prev := GenesisHash
	for i := range forged.Records {
		forged.Records[i].PrevHash = prev
		forged.Records[i].Hash = ComputeHash(prev, forged.Records[i])
		prev = forged.Records[i].Hash
	}
	forged.Normalise()

	result := forged.Verify()
	if result.OK {
		t.Fatal("Verify passed a page whose entry numbers skip")
	}
	if result.Problems[0].What != "numbering" || result.Problems[0].Seq != 2 {
		t.Fatalf("Verify = %+v, want a numbering fault at record 2", result.Problems[0])
	}
}

// The known hole, pinned by a test so it cannot be quietly claimed shut.
// Dropping records from the END of the book leaves a chain that verifies.
// The defence is the head hash noted outside this tool, which is why
// UnprotectedNotice travels with every answer the verify operation gives.
func TestTruncatingTheTailIsNotCaughtByTheChainAlone(t *testing.T) {
	b := sealedBook(t)
	headBefore := b.Head()

	truncated := New()
	truncated.Work, truncated.Items = b.Work, b.Items
	truncated.Records = append(truncated.Records, b.Records[:3]...)
	truncated.Normalise()

	result := truncated.Verify()
	if !result.OK {
		t.Fatalf("the documented hole has closed; update UnprotectedNotice and the README: %+v", result.Problems)
	}
	if result.Head == headBefore || result.Records == len(b.Records) {
		t.Fatal("truncation left the head hash and the record count unchanged, which would make the external anchor useless too")
	}
	if !strings.Contains(result.Unprotected, "head hash") {
		t.Fatal("the verification does not tell the operator what defends against this")
	}
}

func TestHashCoversEveryMeaningfulField(t *testing.T) {
	base := Record{
		Seq: 1, Kind: KindMeasurement, Page: 1, Entry: 1, ItemCode: "1.1", Unit: UnitCum,
		Dims: Dimensions{1, 10000, 1200, 1500}, QtyMicro: 18_000_000, Supersedes: 0,
		Location: "Ch. 0 to 10", MeasuredOn: "2026-03-04", MeasuredBy: "AE (Works)",
		Remark: "", RecordedAt: "2026-03-04T09:01:00Z",
	}
	original := ComputeHash(GenesisHash, base)

	changes := map[string]func(*Record){
		"seq":            func(r *Record) { r.Seq = 2 },
		"kind":           func(r *Record) { r.Kind = KindDeduction },
		"page":           func(r *Record) { r.Page = 2 },
		"entry":          func(r *Record) { r.Entry = 2 },
		"itemCode":       func(r *Record) { r.ItemCode = "2.1" },
		"unit":           func(r *Record) { r.Unit = UnitSqm },
		"nos":            func(r *Record) { r.Dims.Nos = 2 },
		"lmm":            func(r *Record) { r.Dims.LMM = 10001 },
		"bmm":            func(r *Record) { r.Dims.BMM = 1201 },
		"dmm":            func(r *Record) { r.Dims.DMM = 1501 },
		"qtyMicro":       func(r *Record) { r.QtyMicro = 18_000_001 },
		"supersedes":     func(r *Record) { r.Supersedes = 1 },
		"location":       func(r *Record) { r.Location = "Ch. 0 to 11" },
		"measuredOn":     func(r *Record) { r.MeasuredOn = "2026-03-05" },
		"measuredBy":     func(r *Record) { r.MeasuredBy = "JE (Works)" },
		"remark":         func(r *Record) { r.Remark = "approved" },
		"recordedAt":     func(r *Record) { r.RecordedAt = "2026-03-04T09:02:00Z" },
		"sealEntries":    func(r *Record) { r.SealEntries = 1 },
		"sealTotalMicro": func(r *Record) { r.SealTotalMicro = 1 },
	}
	for field, change := range changes {
		t.Run(field, func(t *testing.T) {
			altered := base
			change(&altered)
			if ComputeHash(GenesisHash, altered) == original {
				t.Fatalf("changing %s left the hash unchanged — the field is outside the chain", field)
			}
		})
	}

	// The previous hash is mixed in separately; the same record in a different
	// position in the chain must hash differently.
	if ComputeHash("something else", base) == original {
		t.Fatal("the previous hash is not part of the chain")
	}
}
