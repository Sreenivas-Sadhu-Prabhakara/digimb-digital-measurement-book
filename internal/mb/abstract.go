package mb

import "fmt"

// The abstract is never stored. It is replayed from the records every time it
// is asked for.
//
// That is the whole point of this tool. A stored abstract is a second number
// that can drift from the entries that made it, and the first question an
// auditor asks a measurement book — which entries produce this bill quantity? —
// then has two different answers. Here it has one, and every row carries the
// entries it came from.

// TraceLine is one record's part in an item's abstracted quantity.
type TraceLine struct {
	Seq        int    `json:"seq"`
	Page       int    `json:"page"`
	Entry      int    `json:"entry"`
	Kind       Kind   `json:"kind"`
	Line       string `json:"line"`     // nos × L × B × D as written
	Quantity   string `json:"quantity"` // signed, six places
	Unit       string `json:"unit"`
	Location   string `json:"location,omitempty"`
	MeasuredOn Date   `json:"measuredOn,omitempty"`
	MeasuredBy string `json:"measuredBy,omitempty"`
	RecordedAt string `json:"recordedAt"`
	Remark     string `json:"remark,omitempty"`
	Sealed     bool   `json:"sealed"`
	Supersedes int    `json:"supersedes,omitempty"`

	// Counted says whether this line is part of the total. A line that is not
	// counted stays visible with the reason beside it — a measurement book
	// shows its corrections, it does not hide them.
	Counted bool   `json:"counted"`
	Why     string `json:"why,omitempty"`
}

// Row is one item's abstract.
type Row struct {
	Item Item `json:"item"`

	// Recorded is false when nothing has been measured against this item.
	// When it is false, Quantity and Billing are empty strings and the
	// interface and the exports say "no measurements recorded" in words.
	// They never print a nought, because a nought in a quantity column is a
	// measurement of nothing, which is a different and much more dangerous
	// claim than no measurement at all.
	Recorded bool `json:"recorded"`

	QtyMicro   Micro  `json:"qtyMicro"`
	Quantity   string `json:"quantity"`   // exact, six places
	Billing    string `json:"billing"`    // the same figure to two places
	Additions  string `json:"additions"`  // what the measurements come to
	Deductions string `json:"deductions"` // what the deductions take away

	Counted    int         `json:"counted"`    // lines in the total
	Superseded int         `json:"superseded"` // lines left out because a later entry replaced them
	Pages      []int       `json:"pages"`      // the pages the counted lines are on
	Trace      []TraceLine `json:"trace"`
}

// Abstract is the whole abstract of the book.
type Abstract struct {
	UpTo    int    `json:"upTo"`    // the record it was taken as at; 0 means the whole book
	AsAt    string `json:"asAt"`    // the recording time of that record
	Head    string `json:"head"`    // the book's fingerprint at that point
	Records int    `json:"records"` // records replayed
	Rows    []Row  `json:"rows"`

	// Measured counts the items that have a measurement. Items is every item
	// in the book. When they differ, some rows read "no measurements
	// recorded", and the interface says so at the top rather than leaving the
	// reader to notice.
	Items    int `json:"items"`
	Measured int `json:"measured"`

	// Note is the one-sentence truth about what an abstract is.
	Note string `json:"note"`
}

// AbstractNote is shown wherever an abstract is.
const AbstractNote = "This abstract is not stored. It is worked out again from the measurement entries every time it is asked for, " +
	"so the only way to change a quantity here is to record an entry that changes it, and every figure can be traced back to the entries that made it."

// AbstractAt replays the book up to and including record upTo and returns the
// abstract. upTo of 0, or anything at or past the end, means the whole book.
//
// Replaying to an earlier point is how a quantity already billed is reproduced:
// take the abstract as at the record the bill was cut on and the same figures
// come out, however many corrections have been recorded since.
func (b *Book) AbstractAt(upTo int) (Abstract, error) {
	if upTo <= 0 || upTo > len(b.Records) {
		upTo = len(b.Records)
	}
	records := b.Records[:upTo]

	out := Abstract{
		UpTo:    upTo,
		Records: len(records),
		Head:    GenesisHash,
		Items:   len(b.Items),
		Rows:    []Row{},
		Note:    AbstractNote,
	}
	if upTo > 0 {
		out.Head = records[upTo-1].Hash
		out.AsAt = records[upTo-1].RecordedAt
	}

	// Which records have been superseded, and by what. Only records inside the
	// replay window count: a correction recorded after the point being
	// replayed has not happened yet, as far as this abstract is concerned.
	supersededBy := map[int]Record{}
	for _, r := range records {
		if r.Supersedes != 0 {
			supersededBy[r.Supersedes] = r
		}
	}
	sealed := map[int]bool{}
	for _, r := range records {
		if r.Kind == KindSeal {
			sealed[r.Page] = true
		}
	}

	byItem := map[string]*Row{}
	order := make([]string, 0, len(b.Items))
	for _, item := range b.Items {
		byItem[item.Code] = &Row{Item: item, Trace: []TraceLine{}, Pages: []int{}}
		order = append(order, item.Code)
	}

	additions := map[string]Micro{}
	deductions := map[string]Micro{}
	pageSeen := map[string]map[int]bool{}

	for _, record := range records {
		if record.Kind == KindSeal {
			continue
		}
		row, ok := byItem[record.ItemCode]
		if !ok {
			// An entry against an item that is no longer in the schedule
			// cannot be dropped quietly: the quantity is in the book whether or
			// not the item is in the list. RemoveItem refuses to create this
			// state, so reaching it means the file was edited by hand.
			item := Item{Code: record.ItemCode, Description: "— not in this book's schedule of quantities; the file has been edited by hand —", Unit: record.Unit}
			row = &Row{Item: item, Trace: []TraceLine{}, Pages: []int{}}
			byItem[record.ItemCode] = row
			order = append(order, record.ItemCode)
			out.Items++
		}

		line := TraceLine{
			Seq:        record.Seq,
			Page:       record.Page,
			Entry:      record.Entry,
			Kind:       record.Kind,
			Line:       record.Line(),
			Quantity:   FormatMicro(record.QtyMicro),
			Unit:       record.Unit.Symbol(),
			Location:   record.Location,
			MeasuredOn: record.MeasuredOn,
			MeasuredBy: record.MeasuredBy,
			RecordedAt: record.RecordedAt,
			Remark:     record.Remark,
			Sealed:     sealed[record.Page],
			Supersedes: record.Supersedes,
			Counted:    true,
		}

		if replacement, gone := supersededBy[record.Seq]; gone {
			line.Counted = false
			line.Why = fmt.Sprintf("superseded by entry %d on page %d (record %d)", replacement.Entry, replacement.Page, replacement.Seq)
		}
		if record.Kind == KindCancellation {
			line.Counted = false
			line.Quantity = ""
			if line.Why == "" {
				line.Why = fmt.Sprintf("withdraws entry %d (record %d); it adds no quantity of its own", b.entryNumber(record.Supersedes), record.Supersedes)
			}
		}
		if record.Supersedes != 0 && line.Counted {
			line.Why = fmt.Sprintf("corrects entry %d on page %d (record %d)", b.entryNumber(record.Supersedes), b.pageNumber(record.Supersedes), record.Supersedes)
		}

		row.Trace = append(row.Trace, line)

		if !line.Counted {
			if record.Kind != KindCancellation {
				row.Superseded++
			}
			continue
		}

		row.Counted++
		row.Recorded = true
		total, err := AddMicro(row.QtyMicro, record.QtyMicro)
		if err != nil {
			return Abstract{}, err
		}
		row.QtyMicro = total
		if record.QtyMicro < 0 {
			if deductions[record.ItemCode], err = AddMicro(deductions[record.ItemCode], -record.QtyMicro); err != nil {
				return Abstract{}, err
			}
		} else if additions[record.ItemCode], err = AddMicro(additions[record.ItemCode], record.QtyMicro); err != nil {
			return Abstract{}, err
		}
		if pageSeen[record.ItemCode] == nil {
			pageSeen[record.ItemCode] = map[int]bool{}
		}
		if !pageSeen[record.ItemCode][record.Page] {
			pageSeen[record.ItemCode][record.Page] = true
			row.Pages = append(row.Pages, record.Page)
		}
	}

	for _, code := range order {
		row := byItem[code]
		if row == nil {
			continue
		}
		if row.Recorded {
			row.Quantity = FormatMicro(row.QtyMicro)
			row.Billing = FormatBilling(row.QtyMicro)
			row.Additions = FormatMicro(additions[code])
			row.Deductions = FormatMicro(deductions[code])
			out.Measured++
		}
		out.Rows = append(out.Rows, *row)
	}
	return out, nil
}

// Trace is the abstract of one item, with every entry behind it — the counted
// ones and the superseded ones alike.
func (b *Book) Trace(code string, upTo int) (Row, error) {
	abstract, err := b.AbstractAt(upTo)
	if err != nil {
		return Row{}, err
	}
	for _, row := range abstract.Rows {
		if row.Item.Code == code {
			return row, nil
		}
	}
	return Row{}, fmt.Errorf("item %s is not in this book", code)
}

func (b *Book) entryNumber(seq int) int {
	if seq >= 1 && seq <= len(b.Records) {
		return b.Records[seq-1].Entry
	}
	return 0
}

func (b *Book) pageNumber(seq int) int {
	if seq >= 1 && seq <= len(b.Records) {
		return b.Records[seq-1].Page
	}
	return 0
}
