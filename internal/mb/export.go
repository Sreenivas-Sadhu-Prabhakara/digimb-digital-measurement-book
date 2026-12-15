package mb

// THIS FILE IS THE LAYOUT.
//
// Every column heading, every column order and every row of every export this
// tool writes is defined here and nowhere else. If a department tells you its
// measurement book or abstract must be laid out differently, this is the one
// file to change.
//
// The layout is this tool's own working layout. It is NOT a prescribed
// departmental form, and nothing in this tool reproduces one.
//
// The Measurement Book is a real departmental record. For Central Public Works
// Department works its form, its custody and the rules for recording in it are
// prescribed by the CPWD Works Manual; for a State Public Works Department work
// they are prescribed by that State's own PWD manual or code, and the two do
// not agree with each other in every particular. We could not source a current
// prescribed field layout to build against, so we did not guess one: these
// columns are the fields a measurement needs in order to be checkable, arranged
// in the order a page reads. Check them against what your own division actually
// requires before this export goes in front of an auditor.

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// LayoutNotice is the sentence that has to travel with every export, into the
// interface, the README and the explainer. One string, one place.
const LayoutNotice = "This is DigiMB's own working layout, not a prescribed departmental form. " +
	"The Measurement Book is prescribed by the CPWD Works Manual for CPWD works and by each State PWD's own manual or code for State works, " +
	"and this tool reproduces neither. Check these columns against your own division's current requirement before presenting an export to an auditor."

// NoMeasurement is what goes in a quantity column when nothing has been
// measured. It is never a nought: a nought is a measurement of nothing, which
// is a claim, and this is the absence of a claim.
const NoMeasurement = "no measurements recorded"

// Column headings. The whole layout, in one place.
var (
	bookColumns = []string{
		"Page", "Entry", "Record", "Kind", "Item code", "Description", "Unit",
		"Nos", "L (m)", "B (m)", "D (m)", "Quantity", "Location",
		"Measured on", "Measured by", "Recorded at", "Supersedes record", "Remark",
		"Page sealed", "Record hash",
	}
	abstractColumns = []string{
		"Item code", "Description", "Unit", "Entries counted", "Entries superseded",
		"Pages", "Measured", "Deducted", "Quantity (6 dp)", "Quantity for bill (2 dp)",
	}
	traceColumns = []string{
		"Item code", "Record", "Page", "Entry", "Kind", "Counted", "Why not counted",
		"Nos × L × B × D", "Quantity", "Unit", "Location", "Measured on", "Recorded at",
	}
)

// WriteBookCSV writes the measurement book itself, page by page, entry by
// entry, exactly as recorded — superseded entries included, because a
// measurement book shows its corrections.
func (b *Book) WriteBookCSV(w io.Writer) error {
	out := csv.NewWriter(w)
	if err := writeHeading(out, b, "MEASUREMENT BOOK — entries as recorded"); err != nil {
		return err
	}
	if err := out.Write(bookColumns); err != nil {
		return err
	}
	if len(b.Records) == 0 {
		if err := out.Write([]string{"", "", "", "", "", NoMeasurement}); err != nil {
			return err
		}
		out.Flush()
		return out.Error()
	}
	sealed := map[int]bool{}
	for _, r := range b.Records {
		if r.Kind == KindSeal {
			sealed[r.Page] = true
		}
	}
	for _, r := range b.Records {
		if r.Kind == KindSeal {
			row := []string{
				strconv.Itoa(r.Page), "", strconv.Itoa(r.Seq), "page seal", "",
				fmt.Sprintf("page closed: %d entries, page total %s", r.SealEntries, FormatMicro(r.SealTotalMicro)),
				"", "", "", "", "", "", "", "", "", r.RecordedAt, "", "", "yes", r.Hash,
			}
			if err := out.Write(row); err != nil {
				return err
			}
			continue
		}
		item, _ := b.FindItem(r.ItemCode)
		quantity := FormatMicro(r.QtyMicro)
		if r.Kind == KindCancellation {
			quantity = ""
		}
		supersedes := ""
		if r.Supersedes != 0 {
			supersedes = strconv.Itoa(r.Supersedes)
		}
		row := []string{
			strconv.Itoa(r.Page), strconv.Itoa(r.Entry), strconv.Itoa(r.Seq), string(r.Kind),
			r.ItemCode, item.Description, r.Unit.Symbol(),
			dimOrBlank(r.Dims.Nos, 0), dimOrBlank(r.Dims.LMM, DimensionDecimals),
			dimOrBlank(r.Dims.BMM, DimensionDecimals), dimOrBlank(r.Dims.DMM, DimensionDecimals),
			quantity, r.Location, string(r.MeasuredOn), r.MeasuredBy, r.RecordedAt,
			supersedes, r.Remark, yesNo(sealed[r.Page]), r.Hash,
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteAbstractCSV writes the abstract — the quantities replayed from the
// entries. An item with nothing measured against it says so in words.
func (b *Book) WriteAbstractCSV(w io.Writer, upTo int) error {
	abstract, err := b.AbstractAt(upTo)
	if err != nil {
		return err
	}
	out := csv.NewWriter(w)
	if err := writeHeading(out, b, "ABSTRACT OF QUANTITIES — replayed from the entries, not stored"); err != nil {
		return err
	}
	if err := out.Write(abstractColumns); err != nil {
		return err
	}
	if len(abstract.Rows) == 0 {
		if err := out.Write([]string{"", NoMeasurement}); err != nil {
			return err
		}
		out.Flush()
		return out.Error()
	}
	for _, row := range abstract.Rows {
		quantity, billing := NoMeasurement, NoMeasurement
		measured, deducted := "", ""
		if row.Recorded {
			quantity, billing = row.Quantity, row.Billing
			measured, deducted = row.Additions, row.Deductions
		}
		record := []string{
			row.Item.Code, row.Item.Description, row.Item.Unit.Symbol(),
			strconv.Itoa(row.Counted), strconv.Itoa(row.Superseded),
			pageList(row.Pages), measured, deducted, quantity, billing,
		}
		if err := out.Write(record); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteRAQuantitiesCSV writes the quantities for a running-account bill,
// together with the entries each one came from.
//
// This is an EXPORT and nothing more. It is a file this tool writes and you
// carry across; it is not a connection to any billing system, and nothing here
// talks to one.
func (b *Book) WriteRAQuantitiesCSV(w io.Writer, upTo int) error {
	abstract, err := b.AbstractAt(upTo)
	if err != nil {
		return err
	}
	out := csv.NewWriter(w)
	if err := writeHeading(out, b, "QUANTITIES FOR A RUNNING-ACCOUNT BILL — an export to carry across, not a connection to a billing system"); err != nil {
		return err
	}
	if err := out.Write([]string{"Item code", "Description", "Unit", "Quantity (6 dp)", "Quantity for bill (2 dp)", "From records", "Pages"}); err != nil {
		return err
	}
	wrote := false
	for _, row := range abstract.Rows {
		if !row.Recorded {
			if err := out.Write([]string{row.Item.Code, row.Item.Description, row.Item.Unit.Symbol(), NoMeasurement, NoMeasurement, "", ""}); err != nil {
				return err
			}
			continue
		}
		wrote = true
		records := []string{}
		for _, line := range row.Trace {
			if line.Counted {
				records = append(records, strconv.Itoa(line.Seq))
			}
		}
		record := []string{
			row.Item.Code, row.Item.Description, row.Item.Unit.Symbol(),
			row.Quantity, row.Billing, strings.Join(records, " "), pageList(row.Pages),
		}
		if err := out.Write(record); err != nil {
			return err
		}
	}
	if !wrote {
		if err := out.Write([]string{"", NoMeasurement, "", "", "", "", ""}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteTraceCSV writes every entry behind every abstracted quantity, counted
// and superseded alike: the answer to "which entries produce this figure?".
func (b *Book) WriteTraceCSV(w io.Writer, upTo int) error {
	abstract, err := b.AbstractAt(upTo)
	if err != nil {
		return err
	}
	out := csv.NewWriter(w)
	if err := writeHeading(out, b, "TRACE — the entries behind every abstracted quantity"); err != nil {
		return err
	}
	if err := out.Write(traceColumns); err != nil {
		return err
	}
	for _, row := range abstract.Rows {
		if len(row.Trace) == 0 {
			if err := out.Write([]string{row.Item.Code, "", "", "", "", "", NoMeasurement}); err != nil {
				return err
			}
			continue
		}
		for _, line := range row.Trace {
			record := []string{
				row.Item.Code, strconv.Itoa(line.Seq), strconv.Itoa(line.Page), strconv.Itoa(line.Entry),
				string(line.Kind), yesNo(line.Counted), line.Why, line.Line, line.Quantity, line.Unit,
				line.Location, string(line.MeasuredOn), line.RecordedAt,
			}
			if err := out.Write(record); err != nil {
				return err
			}
		}
	}
	out.Flush()
	return out.Error()
}

// writeHeading puts the work's details, the book's fingerprint and the layout
// notice at the top of every export, so a file that has been e-mailed on still
// says what it is and what it is not.
func writeHeading(out *csv.Writer, b *Book, title string) error {
	rows := [][]string{
		{title},
		{LayoutNotice},
		{"Work", b.Work.Name},
		{"Agreement no.", b.Work.AgreementNo},
		{"Department / division", b.Work.Department},
		{"Measurement book no.", b.Work.MBNo},
		{"Records in the book", strconv.Itoa(len(b.Records))},
		{"Book fingerprint (head hash)", b.Head()},
		{"Quantities are exact to", strconv.Itoa(QuantityDecimals) + " decimal places of the item unit; dimensions to " + strconv.Itoa(DimensionDecimals) + " (millimetres)"},
		{},
	}
	for _, row := range rows {
		if err := out.Write(row); err != nil {
			return err
		}
	}
	return nil
}

func dimOrBlank(value int64, decimals int) string {
	if value == 0 {
		return ""
	}
	return formatScaled(value, decimals)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func pageList(pages []int) string {
	out := make([]string, 0, len(pages))
	for _, page := range pages {
		out = append(out, strconv.Itoa(page))
	}
	return strings.Join(out, " ")
}
