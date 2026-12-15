package mb

import (
	"strings"
	"testing"
	"time"
)

// at makes a fixed recording time so tests do not depend on the clock.
func at(minute int) time.Time {
	return time.Date(2026, time.March, 4, 9, minute, 0, 0, time.UTC)
}

// bookWithItems is the fixture most tests start from: a small road job.
func bookWithItems(t *testing.T) *Book {
	t.Helper()
	b := New()
	b.Work = Work{Name: "Approach road, Ward 7", AgreementNo: "EE/W7/2026-27/14", Department: "PWD (R&B) Division II", MBNo: "MB-118"}
	for _, item := range []struct{ code, desc, unit string }{
		{"1.1", "Earthwork in excavation for foundation", "cum"},
		{"2.1", "Cement concrete 1:4:8 in foundation", "cum"},
		{"3.1", "Cement plaster 12 mm thick", "sqm"},
		{"4.1", "Kerb stone laid to line and level", "rm"},
		{"5.1", "RCC drain cover, precast", "nos"},
	} {
		if _, err := b.AddItem(item.code, item.desc, item.unit); err != nil {
			t.Fatalf("AddItem(%s): %v", item.code, err)
		}
	}
	return b
}

func measure(t *testing.T, b *Book, d Draft, minute int) Record {
	t.Helper()
	if d.MeasuredOn == "" {
		d.MeasuredOn = "2026-03-04"
	}
	if d.Kind == "" {
		d.Kind = KindMeasurement
	}
	record, err := b.Append(d, at(minute))
	if err != nil {
		t.Fatalf("Append(%+v): %v", d, err)
	}
	return record
}

func TestAppendNumbersPagesAndEntriesWithoutGaps(t *testing.T) {
	b := bookWithItems(t)
	first := measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", D: "1.500", Location: "Ch. 0 to 10, LHS"}, 1)
	second := measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", D: "1.500", Location: "Ch. 10 to 20, LHS"}, 2)

	if first.Seq != 1 || first.Page != 1 || first.Entry != 1 {
		t.Fatalf("first record = seq %d page %d entry %d, want 1/1/1", first.Seq, first.Page, first.Entry)
	}
	if second.Seq != 2 || second.Page != 1 || second.Entry != 2 {
		t.Fatalf("second record = seq %d page %d entry %d, want 2/1/2", second.Seq, second.Page, second.Entry)
	}
	if first.PrevHash != GenesisHash {
		t.Fatalf("first record chains to %q, want the genesis value", first.PrevHash)
	}
	if second.PrevHash != first.Hash {
		t.Fatal("the second record does not chain to the first")
	}

	// An explicit page that is not the open page is refused: pages never skip.
	if _, err := b.Append(Draft{Kind: KindMeasurement, Page: 3, ItemCode: "1.1", Nos: "1", L: "1.000", B: "1.000", D: "1.000", MeasuredOn: "2026-03-04"}, at(3)); err == nil {
		t.Fatal("page 3 was accepted while the book is on page 1")
	}
}

func TestSealedPageTakesNothingMore(t *testing.T) {
	b := bookWithItems(t)
	measure(t, b, Draft{ItemCode: "2.1", Nos: "4", L: "1.500", B: "1.500", D: "0.300"}, 1)

	seal, err := b.Seal(1, at(5))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if seal.SealEntries != 1 || seal.SealTotalMicro != 2_700_000 {
		t.Fatalf("seal attests %d entries totalling %s, want 1 entry totalling 2.700000", seal.SealEntries, FormatMicro(seal.SealTotalMicro))
	}

	if _, err := b.Append(Draft{Kind: KindMeasurement, Page: 1, ItemCode: "2.1", Nos: "1", L: "1.000", B: "1.000", D: "1.000", MeasuredOn: "2026-03-04"}, at(6)); err == nil {
		t.Fatal("a sealed page accepted another entry")
	} else if !strings.Contains(err.Error(), "sealed") {
		t.Fatalf("error = %q, want it to say the page is sealed", err)
	}

	// The next entry starts a fresh page, numbered from entry 1 again.
	next := measure(t, b, Draft{ItemCode: "2.1", Nos: "1", L: "1.000", B: "1.000", D: "1.000"}, 7)
	if next.Page != 2 || next.Entry != 1 {
		t.Fatalf("next record = page %d entry %d, want page 2 entry 1", next.Page, next.Entry)
	}
	if _, err := b.Seal(1, at(8)); err == nil {
		t.Fatal("page 1 was sealed twice")
	}
}

func TestAnEmptyPageCannotBeSealed(t *testing.T) {
	b := bookWithItems(t)
	if _, err := b.Seal(1, at(1)); err == nil {
		t.Fatal("an empty page was sealed")
	} else if !strings.Contains(err.Error(), "no measurements recorded") {
		t.Fatalf("error = %q, want it to say no measurements are recorded", err)
	}
}

func TestCorrectionsAndCancellations(t *testing.T) {
	b := bookWithItems(t)
	wrong := measure(t, b, Draft{ItemCode: "3.1", Nos: "1", L: "10.000", B: "3.000", Location: "Room 4, north wall"}, 1)
	if _, err := b.Seal(1, at(2)); err != nil {
		t.Fatalf("Seal: %v", err)
	}

	// The page is sealed, so the correction goes on the next page and says
	// what it replaces. This is the only way to change a quantity.
	fixed := measure(t, b, Draft{
		ItemCode: "3.1", Nos: "1", L: "10.000", B: "2.700",
		Location: "Room 4, north wall", Remark: "re-measured; wall is 2.700 high, not 3.000",
		Supersedes: wrong.Seq,
	}, 3)
	if fixed.Page != 2 || fixed.Supersedes != wrong.Seq {
		t.Fatalf("correction = page %d supersedes %d, want page 2 superseding %d", fixed.Page, fixed.Supersedes, wrong.Seq)
	}

	// The same entry cannot be superseded twice.
	if _, err := b.Append(Draft{Kind: KindMeasurement, ItemCode: "3.1", Nos: "1", L: "10.000", B: "2.600", MeasuredOn: "2026-03-04", Supersedes: wrong.Seq}, at(4)); err == nil {
		t.Fatal("the same entry was superseded twice")
	}

	// A correction cannot move quantity to a different item.
	if _, err := b.Append(Draft{Kind: KindMeasurement, ItemCode: "4.1", Nos: "1", L: "10.000", MeasuredOn: "2026-03-04", Supersedes: fixed.Seq}, at(5)); err == nil {
		t.Fatal("a correction moved quantity to another item")
	}

	// A cancellation must name an entry, carry no dimensions and give a reason.
	for _, tc := range []struct {
		name  string
		draft Draft
		errIs string
	}{
		{"no target", Draft{Kind: KindCancellation, Remark: "wrong"}, "must name the entry"},
		{"no reason", Draft{Kind: KindCancellation, Supersedes: fixed.Seq}, "say why"},
		{"with dimensions", Draft{Kind: KindCancellation, Supersedes: fixed.Seq, Nos: "1", Remark: "wrong"}, "measures nothing"},
		{"no such entry", Draft{Kind: KindCancellation, Supersedes: 99, Remark: "wrong"}, "no entry 99"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.draft.MeasuredOn = "2026-03-04"
			if _, err := b.Append(tc.draft, at(6)); err == nil || !strings.Contains(err.Error(), tc.errIs) {
				t.Fatalf("Append = %v, want an error about %q", err, tc.errIs)
			}
		})
	}

	cancelled, err := b.Append(Draft{Kind: KindCancellation, Supersedes: fixed.Seq, Remark: "work removed from scope by the engineer", MeasuredOn: "2026-03-05"}, at(7))
	if err != nil {
		t.Fatalf("cancellation: %v", err)
	}
	if cancelled.QtyMicro != 0 || cancelled.ItemCode != "3.1" {
		t.Fatalf("cancellation = %s against %s, want nought against 3.1", FormatMicro(cancelled.QtyMicro), cancelled.ItemCode)
	}

	// A page seal is not something that can be superseded.
	if _, err := b.Append(Draft{Kind: KindCancellation, Supersedes: 2, Remark: "no", MeasuredOn: "2026-03-05"}, at(8)); err == nil {
		t.Fatal("a page seal was superseded")
	}
}

func TestAppendRefusesWhatCannotBeAudited(t *testing.T) {
	b := bookWithItems(t)
	cases := []struct {
		name  string
		draft Draft
		errIs string
	}{
		{"no kind", Draft{ItemCode: "1.1", Nos: "1", L: "1.000", B: "1.000", D: "1.000", MeasuredOn: "2026-03-04"}, "measurement, a deduction"},
		{"a seal written as an entry", Draft{Kind: KindSeal, MeasuredOn: "2026-03-04"}, "seal operation"},
		{"an unknown kind", Draft{Kind: "adjustment", MeasuredOn: "2026-03-04"}, "not something this book records"},
		{"no measurement date", Draft{Kind: KindMeasurement, ItemCode: "1.1", Nos: "1", L: "1.000", B: "1.000", D: "1.000"}, "the date the work was measured"},
		{"a bad date", Draft{Kind: KindMeasurement, ItemCode: "1.1", Nos: "1", L: "1.000", B: "1.000", D: "1.000", MeasuredOn: "04-03-2026"}, "YYYY-MM-DD"},
		{"no item", Draft{Kind: KindMeasurement, Nos: "1", L: "1.000", B: "1.000", D: "1.000", MeasuredOn: "2026-03-04"}, "which item"},
		{"an item not in the book", Draft{Kind: KindMeasurement, ItemCode: "9.9", Nos: "1", L: "1.000", B: "1.000", D: "1.000", MeasuredOn: "2026-03-04"}, "not in this book"},
		{"a control character in the location", Draft{Kind: KindMeasurement, ItemCode: "1.1", Nos: "1", L: "1.000", B: "1.000", D: "1.000", MeasuredOn: "2026-03-04", Location: "Ch. 0\x1fto 10"}, "control character"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(b.Records)
			_, err := b.Append(tc.draft, at(1))
			if err == nil || !strings.Contains(err.Error(), tc.errIs) {
				t.Fatalf("Append = %v, want an error about %q", err, tc.errIs)
			}
			if len(b.Records) != before {
				t.Fatal("a refused entry still changed the book")
			}
		})
	}
}

// The unit is what every earlier entry against an item meant. It cannot change
// once anything has been measured, and an entry always takes the item's unit,
// so two units can never appear under one item.
func TestItemUnitIsFrozenAndNeverMixed(t *testing.T) {
	b := bookWithItems(t)

	if _, err := b.AddItem("1.1", "Earthwork again", "sqm"); err == nil {
		t.Fatal("a duplicate item code was accepted")
	}
	if err := b.RemoveItem("1.1"); err != nil {
		t.Fatalf("RemoveItem on an unmeasured item: %v", err)
	}
	if _, err := b.AddItem("1.1", "Earthwork in excavation for foundation", "cum"); err != nil {
		t.Fatalf("AddItem: %v", err)
	}

	measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", D: "1.500"}, 1)

	if err := b.RemoveItem("1.1"); err == nil {
		t.Fatal("an item with measurements against it was removed")
	}
	if _, err := b.AmendItemDescription("1.1", "Earthwork in excavation, all kinds of soil"); err != nil {
		t.Fatalf("AmendItemDescription: %v", err)
	}
	item, _ := b.FindItem("1.1")
	if item.Unit != UnitCum {
		t.Fatalf("item unit = %s after an amendment, want cum", item.Unit)
	}

	// An area measurement cannot be smuggled onto a volume item: the entry
	// takes the item's unit, so leaving D out is simply refused.
	if _, err := b.Append(Draft{Kind: KindMeasurement, ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", MeasuredOn: "2026-03-04"}, at(2)); err == nil {
		t.Fatal("a volume item accepted a line with no depth")
	}
}

func TestPagesAndHead(t *testing.T) {
	b := bookWithItems(t)
	if b.Head() != GenesisHash || b.CurrentPage() != 1 || len(b.Pages()) != 0 {
		t.Fatal("an empty book does not read as empty")
	}
	measure(t, b, Draft{ItemCode: "5.1", Nos: "6"}, 1)
	if _, err := b.Seal(1, at(2)); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	measure(t, b, Draft{ItemCode: "5.1", Nos: "4"}, 3)

	pages := b.Pages()
	if len(pages) != 2 {
		t.Fatalf("Pages = %d, want 2", len(pages))
	}
	if !pages[0].Sealed || pages[0].Entries != 1 {
		t.Fatalf("page 1 = %+v, want sealed with 1 entry", pages[0])
	}
	if pages[1].Sealed || pages[1].Entries != 1 {
		t.Fatalf("page 2 = %+v, want open with 1 entry", pages[1])
	}
	if b.Head() != b.Records[len(b.Records)-1].Hash {
		t.Fatal("the head is not the last record's hash")
	}
}
