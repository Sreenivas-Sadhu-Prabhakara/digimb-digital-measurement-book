package mb

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
)

func exportRows(t *testing.T, write func(*bytes.Buffer) error) [][]string {
	t.Helper()
	var buf bytes.Buffer
	if err := write(&buf); err != nil {
		t.Fatalf("export: %v", err)
	}
	reader := csv.NewReader(strings.NewReader(buf.String()))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatalf("the export is not valid CSV: %v", err)
	}
	return rows
}

// Every export has to carry the sentence that says the layout is this tool's
// own and not a departmental form. Trap: a file that gets e-mailed on without
// it is a file that looks official.
func TestEveryExportCarriesTheLayoutNotice(t *testing.T) {
	b := sealedBook(t)
	exports := map[string]func(*bytes.Buffer) error{
		"book":     func(w *bytes.Buffer) error { return b.WriteBookCSV(w) },
		"abstract": func(w *bytes.Buffer) error { return b.WriteAbstractCSV(w, 0) },
		"ra":       func(w *bytes.Buffer) error { return b.WriteRAQuantitiesCSV(w, 0) },
		"trace":    func(w *bytes.Buffer) error { return b.WriteTraceCSV(w, 0) },
	}
	for name, write := range exports {
		t.Run(name, func(t *testing.T) {
			rows := exportRows(t, write)
			joined := ""
			for _, row := range rows {
				joined += strings.Join(row, "|") + "\n"
			}
			if !strings.Contains(joined, LayoutNotice) {
				t.Fatal("the export does not carry the layout notice")
			}
			if !strings.Contains(joined, "CPWD Works Manual") {
				t.Fatal("the notice does not name what prescribes a measurement book")
			}
			if !strings.Contains(joined, b.Head()) {
				t.Fatal("the export does not carry the book's fingerprint")
			}
		})
	}
}

func TestBookExportShowsEveryRecordIncludingSealsAndCorrections(t *testing.T) {
	b := bookWithItems(t)
	wrong := measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", D: "1.500", Location: "Ch. 0 to 10"}, 1)
	if _, err := b.Seal(1, at(2)); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "9.000", B: "1.200", D: "1.500", Location: "Ch. 0 to 9", Remark: "chainage re-pegged", Supersedes: wrong.Seq}, 3)

	rows := exportRows(t, func(w *bytes.Buffer) error { return b.WriteBookCSV(w) })
	header := -1
	for i, row := range rows {
		if len(row) > 0 && row[0] == "Page" {
			header = i
			break
		}
	}
	if header < 0 {
		t.Fatal("the book export has no column headings")
	}
	body := rows[header+1:]
	if len(body) != 3 {
		t.Fatalf("the export has %d rows, want all three records", len(body))
	}
	if body[0][3] != "measurement" || body[0][11] != "18.000000" {
		t.Fatalf("the first row reads %v", body[0])
	}
	if body[1][3] != "page seal" || body[1][18] != "yes" {
		t.Fatalf("the seal row reads %v", body[1])
	}
	if body[2][16] != "1" {
		t.Fatalf("the correction does not name the record it supersedes: %v", body[2])
	}
	// Dimensions the unit does not use are blank, never nought.
	if body[0][8] != "10.000" || body[0][9] != "1.200" || body[0][10] != "1.500" {
		t.Fatalf("the dimension columns read %q %q %q", body[0][8], body[0][9], body[0][10])
	}
}

func TestExportsSayNoMeasurementsRatherThanNought(t *testing.T) {
	b := bookWithItems(t)
	measure(t, b, Draft{ItemCode: "1.1", Nos: "1", L: "10.000", B: "1.200", D: "1.500"}, 1)

	for name, write := range map[string]func(*bytes.Buffer) error{
		"abstract": func(w *bytes.Buffer) error { return b.WriteAbstractCSV(w, 0) },
		"ra":       func(w *bytes.Buffer) error { return b.WriteRAQuantitiesCSV(w, 0) },
		"trace":    func(w *bytes.Buffer) error { return b.WriteTraceCSV(w, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			rows := exportRows(t, write)
			sawPhrase, sawMeasured := false, false
			for _, row := range rows {
				line := strings.Join(row, "|")
				if strings.Contains(line, NoMeasurement) {
					sawPhrase = true
				}
				if strings.Contains(line, "18.000000") {
					sawMeasured = true
				}
				// No quantity column may read a bare nought for an item that
				// was never measured.
				if strings.HasPrefix(line, "2.1|") && strings.Contains(line, "|0.000000") {
					t.Fatalf("an unmeasured item exports a nought: %s", line)
				}
			}
			if !sawPhrase {
				t.Fatalf("%s does not say %q for the four unmeasured items", name, NoMeasurement)
			}
			if !sawMeasured {
				t.Fatalf("%s does not carry the quantity that was measured", name)
			}
		})
	}
}

func TestAnEmptyBookExportsAsEmptyNotAsZero(t *testing.T) {
	b := New()
	b.Normalise()
	for name, write := range map[string]func(*bytes.Buffer) error{
		"book":     func(w *bytes.Buffer) error { return b.WriteBookCSV(w) },
		"abstract": func(w *bytes.Buffer) error { return b.WriteAbstractCSV(w, 0) },
		"ra":       func(w *bytes.Buffer) error { return b.WriteRAQuantitiesCSV(w, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			rows := exportRows(t, write)
			joined := ""
			for _, row := range rows {
				joined += strings.Join(row, "|") + "\n"
			}
			if !strings.Contains(joined, NoMeasurement) {
				t.Fatalf("an empty book exports without saying %q:\n%s", NoMeasurement, joined)
			}
		})
	}
}

func TestRAExportNamesTheRecordsBehindEachQuantity(t *testing.T) {
	b := bookWithItems(t)
	measure(t, b, Draft{ItemCode: "4.1", Nos: "1", L: "25.000", Location: "LHS kerb"}, 1)
	measure(t, b, Draft{ItemCode: "4.1", Nos: "1", L: "25.000", Location: "RHS kerb"}, 2)

	rows := exportRows(t, func(w *bytes.Buffer) error { return b.WriteRAQuantitiesCSV(w, 0) })
	found := false
	for _, row := range rows {
		if len(row) > 5 && row[0] == "4.1" {
			found = true
			if row[3] != "50.000000" || row[4] != "50.00" {
				t.Fatalf("quantity columns read %q and %q", row[3], row[4])
			}
			if row[5] != "1 2" {
				t.Fatalf("the records behind the quantity read %q, want \"1 2\"", row[5])
			}
		}
	}
	if !found {
		t.Fatal("item 4.1 is not in the running-account export")
	}
}
