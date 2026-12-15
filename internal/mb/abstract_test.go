package mb

import (
	"strings"
	"testing"
)

func rowFor(t *testing.T, a Abstract, code string) Row {
	t.Helper()
	for _, row := range a.Rows {
		if row.Item.Code == code {
			return row
		}
	}
	t.Fatalf("item %s is not in the abstract", code)
	return Row{}
}

// An item with nothing measured against it must read as "no measurements
// recorded". It must never be a nought that the abstract quietly totals: a
// nought is a measurement of nothing, and that is a different claim.
func TestAnUnmeasuredItemIsNeverANought(t *testing.T) {
	b := bookWithItems(t)
	abstract, err := b.AbstractAt(0)
	if err != nil {
		t.Fatalf("AbstractAt: %v", err)
	}
	if abstract.Measured != 0 || abstract.Items != 5 {
		t.Fatalf("abstract = %d of %d items measured, want 0 of 5", abstract.Measured, abstract.Items)
	}
	for _, row := range abstract.Rows {
		if row.Recorded {
			t.Fatalf("item %s reads as measured in an empty book", row.Item.Code)
		}
		if row.Quantity != "" || row.Billing != "" {
			t.Fatalf("item %s prints a quantity of %q / %q where nothing is recorded", row.Item.Code, row.Quantity, row.Billing)
		}
		if len(row.Trace) != 0 {
			t.Fatalf("item %s has a trace in an empty book", row.Item.Code)
		}
	}

	// Measuring one item must not make the other four read as nought either.
	measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", D: "1.500"}, 1)
	abstract, err = b.AbstractAt(0)
	if err != nil {
		t.Fatalf("AbstractAt: %v", err)
	}
	if abstract.Measured != 1 {
		t.Fatalf("abstract = %d items measured, want 1", abstract.Measured)
	}
	if rowFor(t, abstract, "2.1").Recorded {
		t.Fatal("an untouched item reads as measured")
	}
}

// nos × L × B × D across pages, with a deduction, the way a real page reads.
func TestAbstractAcrossPagesWithADeduction(t *testing.T) {
	b := bookWithItems(t)
	// Page 1: two runs of excavation.
	measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", D: "1.500", Location: "Ch. 0 to 10, LHS"}, 1)
	measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", D: "1.500", Location: "Ch. 10 to 20, LHS"}, 2)
	if _, err := b.Seal(1, at(3)); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	// Page 2: a third run, and a rock pocket that is not to be paid for.
	measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "5.000", B: "1.200", D: "1.500", Location: "Ch. 20 to 25, LHS"}, 4)
	measure(t, b, Draft{Kind: KindDeduction, ItemCode: "1.1", Nos: "1", L: "2.000", B: "1.200", D: "0.500", Location: "Rock pocket at Ch. 22", Remark: "existing rock, not excavated"}, 5)

	abstract, err := b.AbstractAt(0)
	if err != nil {
		t.Fatalf("AbstractAt: %v", err)
	}
	row := rowFor(t, abstract, "1.1")

	// 18.000000 + 18.000000 + 9.000000 − 1.200000
	if row.Quantity != "43.800000" || row.Billing != "43.80" {
		t.Fatalf("quantity = %s (%s), want 43.800000 (43.80)", row.Quantity, row.Billing)
	}
	if row.Additions != "45.000000" || row.Deductions != "1.200000" {
		t.Fatalf("additions %s, deductions %s; want 45.000000 and 1.200000", row.Additions, row.Deductions)
	}
	if len(row.Pages) != 2 || row.Pages[0] != 1 || row.Pages[1] != 2 {
		t.Fatalf("pages = %v, want [1 2]", row.Pages)
	}
	if row.Counted != 4 || row.Superseded != 0 {
		t.Fatalf("counted %d superseded %d, want 4 and 0", row.Counted, row.Superseded)
	}

	// The deduction is held as a negative quantity and shown as one.
	deduction := row.Trace[3]
	if deduction.Kind != KindDeduction || deduction.Quantity != "-1.200000" {
		t.Fatalf("the deduction reads %s %s, want a deduction of -1.200000", deduction.Kind, deduction.Quantity)
	}
	if !row.Trace[0].Sealed || row.Trace[3].Sealed {
		t.Fatal("the trace does not show which entries are on a sealed page")
	}

	// Asked twice, the same total: the abstract is replayed, not accumulated.
	again, err := b.AbstractAt(0)
	if err != nil {
		t.Fatalf("AbstractAt: %v", err)
	}
	if rowFor(t, again, "1.1").Quantity != row.Quantity {
		t.Fatal("two abstracts of the same book gave two totals")
	}
	if rowFor(t, again, "1.1").QtyMicro != row.QtyMicro {
		t.Fatal("two abstracts of the same book gave two quantities")
	}
}

func TestACorrectionReplacesTheEntryItSupersedes(t *testing.T) {
	b := bookWithItems(t)
	wrong := measure(t, b, Draft{ItemCode: "3.1", Nos: "1", L: "10.000", B: "3.000", Location: "Room 4, north wall"}, 1)
	if _, err := b.Seal(1, at(2)); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	measure(t, b, Draft{
		ItemCode: "3.1", Nos: "1", L: "10.000", B: "2.700", Location: "Room 4, north wall",
		Remark: "re-measured; wall is 2.700 high", Supersedes: wrong.Seq,
	}, 3)

	abstract, err := b.AbstractAt(0)
	if err != nil {
		t.Fatalf("AbstractAt: %v", err)
	}
	row := rowFor(t, abstract, "3.1")
	if row.Quantity != "27.000000" {
		t.Fatalf("quantity = %s, want 27.000000 — the superseded 30.000000 is still being counted", row.Quantity)
	}
	if row.Counted != 1 || row.Superseded != 1 {
		t.Fatalf("counted %d superseded %d, want 1 and 1", row.Counted, row.Superseded)
	}
	// The superseded entry stays visible with its reason: a measurement book
	// shows its corrections rather than hiding them.
	if len(row.Trace) != 2 {
		t.Fatalf("trace has %d lines, want both the original and the correction", len(row.Trace))
	}
	if row.Trace[0].Counted || !strings.Contains(row.Trace[0].Why, "superseded by entry 1 on page 2") {
		t.Fatalf("the superseded line reads %+v; it must say what replaced it", row.Trace[0])
	}
	if !row.Trace[1].Counted || !strings.Contains(row.Trace[1].Why, "corrects entry 1 on page 1") {
		t.Fatalf("the correction reads %+v; it must say what it corrects", row.Trace[1])
	}
	if row.Trace[0].Quantity != "30.000000" {
		t.Fatalf("the superseded line no longer shows what it said: %s", row.Trace[0].Quantity)
	}
}

func TestACancelledEntryLeavesNoQuantity(t *testing.T) {
	b := bookWithItems(t)
	entry := measure(t, b, Draft{ItemCode: "5.1", Nos: "6", Location: "Drain D1"}, 1)
	measure(t, b, Draft{ItemCode: "5.1", Nos: "4", Location: "Drain D2"}, 2)
	if _, err := b.Append(Draft{Kind: KindCancellation, Supersedes: entry.Seq, Remark: "D1 covers supplied by the department, not by us", MeasuredOn: "2026-03-05"}, at(3)); err != nil {
		t.Fatalf("cancellation: %v", err)
	}

	abstract, err := b.AbstractAt(0)
	if err != nil {
		t.Fatalf("AbstractAt: %v", err)
	}
	row := rowFor(t, abstract, "5.1")
	if row.Quantity != "4.000000" {
		t.Fatalf("quantity = %s, want 4.000000", row.Quantity)
	}
	if len(row.Trace) != 3 {
		t.Fatalf("trace has %d lines, want all three records", len(row.Trace))
	}
	if row.Trace[2].Counted || row.Trace[2].Quantity != "" {
		t.Fatalf("the cancellation contributes %q and counts as %v; it must contribute nothing", row.Trace[2].Quantity, row.Trace[2].Counted)
	}
	if !strings.Contains(row.Trace[0].Why, "superseded") {
		t.Fatalf("the withdrawn entry does not say so: %s", row.Trace[0].Why)
	}
}

// An abstract replayed to an earlier record reproduces the figure that was
// billed then, however many corrections have been recorded since.
func TestReplayingToAnEarlierRecordReproducesTheBilledFigure(t *testing.T) {
	b := bookWithItems(t)
	wrong := measure(t, b, Draft{ItemCode: "2.1", Nos: "4", L: "1.500", B: "1.500", D: "0.300", Location: "Footings F1 to F4"}, 1)
	seal, err := b.Seal(1, at(2))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	atBill, err := b.AbstractAt(seal.Seq)
	if err != nil {
		t.Fatalf("AbstractAt: %v", err)
	}
	billed := rowFor(t, atBill, "2.1").Quantity
	if billed != "2.700000" {
		t.Fatalf("the first bill quantity = %s, want 2.700000", billed)
	}

	// A correction arrives after the bill was cut.
	measure(t, b, Draft{
		ItemCode: "2.1", Nos: "4", L: "1.500", B: "1.500", D: "0.250",
		Location: "Footings F1 to F4", Remark: "depth re-checked against the drawing", Supersedes: wrong.Seq,
	}, 3)

	now, err := b.AbstractAt(0)
	if err != nil {
		t.Fatalf("AbstractAt: %v", err)
	}
	if got := rowFor(t, now, "2.1").Quantity; got != "2.250000" {
		t.Fatalf("the current quantity = %s, want 2.250000", got)
	}

	// Going back to the record the bill was cut on gives the old figure again.
	replayed, err := b.AbstractAt(seal.Seq)
	if err != nil {
		t.Fatalf("AbstractAt: %v", err)
	}
	if got := rowFor(t, replayed, "2.1").Quantity; got != billed {
		t.Fatalf("replayed to record %d the quantity = %s, want the billed %s", seal.Seq, got, billed)
	}
	if replayed.Head != atBill.Head || replayed.UpTo != seal.Seq {
		t.Fatal("the replayed abstract does not identify the point it was taken at")
	}
}

func TestAbstractCarriesItsOwnExplanation(t *testing.T) {
	b := bookWithItems(t)
	abstract, err := b.AbstractAt(0)
	if err != nil {
		t.Fatalf("AbstractAt: %v", err)
	}
	if !strings.Contains(abstract.Note, "not stored") {
		t.Fatalf("the abstract does not say it is derived: %q", abstract.Note)
	}
}

func TestTraceNamesAMissingItemRatherThanReturningNothing(t *testing.T) {
	b := bookWithItems(t)
	if _, err := b.Trace("9.9", 0); err == nil {
		t.Fatal("a trace of an item that is not in the book came back without an error")
	}
	row, err := b.Trace("1.1", 0)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	if row.Recorded {
		t.Fatal("an unmeasured item traces as measured")
	}
}
