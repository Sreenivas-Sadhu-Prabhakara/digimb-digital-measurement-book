package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/digimb-digital-measurement-book/internal/mb"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large: one measurement line at a time.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
//
// Note what is NOT in the routing table: there is no PUT or PATCH on an entry
// and no DELETE of anything in the book. That absence is the product. The only
// ways the book changes are POST /api/entry, which appends, and POST /api/seal,
// which closes a page.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/book", s.handleBook)
	s.mux.HandleFunc("GET /api/abstract", s.handleAbstract)
	s.mux.HandleFunc("GET /api/trace", s.handleTrace)
	s.mux.HandleFunc("GET /api/verify", s.handleVerify)

	s.mux.HandleFunc("GET /api/measurement-book.csv", s.handleBookCSV)
	s.mux.HandleFunc("GET /api/abstract.csv", s.handleAbstractCSV)
	s.mux.HandleFunc("GET /api/ra-quantities.csv", s.handleRACSV)
	s.mux.HandleFunc("GET /api/trace.csv", s.handleTraceCSV)

	s.mux.HandleFunc("POST /api/entry", s.handleEntry)
	s.mux.HandleFunc("POST /api/seal", s.handleSeal)
	s.mux.HandleFunc("POST /api/item", s.handleAddItem)
	s.mux.HandleFunc("PUT /api/item", s.handleAmendItem)
	s.mux.HandleFunc("DELETE /api/item", s.handleRemoveItem)
	s.mux.HandleFunc("PUT /api/work", s.handlePutWork)
}

// ---------- reads ----------

type stateResponse struct {
	Today       mb.Date       `json:"today"`
	DataFile    string        `json:"dataFile"`
	Work        mb.Work       `json:"work"`
	Items       []mb.Item     `json:"items"`
	Pages       []mb.Page     `json:"pages"`
	CurrentPage int           `json:"currentPage"`
	Records     int           `json:"records"`
	Head        string        `json:"head"`
	Units       []mb.UnitInfo `json:"units"`
	Verified    bool          `json:"verified"`
	Problems    []mb.Problem  `json:"problems"`

	// The three sentences that have to be on the screen, not only in the
	// README. They are constants in the domain so there is one copy of each.
	LayoutNotice  string `json:"layoutNotice"`
	Unprotected   string `json:"unprotected"`
	AbstractNote  string `json:"abstractNote"`
	NoMeasurement string `json:"noMeasurement"`

	// How finely this book records, stated where the operator can see it.
	DimensionDecimals int `json:"dimensionDecimals"`
	QuantityDecimals  int `json:"quantityDecimals"`
	BillingDecimals   int `json:"billingDecimals"`

	// The sibling tool that turns these quantities into a bill. A link, not an
	// integration: see the note in the interface.
	RABillTool string `json:"raBillTool"`
}

// RABillTool is the companion that prices quantities into a running-account
// bill. DigiMB writes a file; nothing here connects to it.
const RABillTool = "https://sreenivas-sadhu-prabhakara.github.io/rabill-running-account-bill-generator/"

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:             mb.Today(),
		DataFile:          s.store.Path(),
		Items:             []mb.Item{},
		Pages:             []mb.Page{},
		Units:             mb.Units(),
		Problems:          []mb.Problem{},
		LayoutNotice:      mb.LayoutNotice,
		Unprotected:       mb.UnprotectedNotice,
		AbstractNote:      mb.AbstractNote,
		NoMeasurement:     mb.NoMeasurement,
		DimensionDecimals: mb.DimensionDecimals,
		QuantityDecimals:  mb.QuantityDecimals,
		BillingDecimals:   mb.BillingDecimals,
		RABillTool:        RABillTool,
	}
	s.store.Read(func(b *mb.Book) {
		out.Work = b.Work
		out.Items = append(out.Items, b.Items...)
		out.Pages = append(out.Pages, b.Pages()...)
		out.CurrentPage = b.CurrentPage()
		out.Records = len(b.Records)
		out.Head = b.Head()
		result := b.Verify()
		out.Verified = result.OK
		out.Problems = append(out.Problems, result.Problems...)
	})
	writeJSON(w, http.StatusOK, out)
}

type bookResponse struct {
	Records []recordView `json:"records"`
	Pages   []mb.Page    `json:"pages"`
	Head    string       `json:"head"`
}

// recordView is a record with the few things the page needs spelled out, so
// the browser never has to do arithmetic on a quantity.
type recordView struct {
	mb.Record
	Line            string `json:"line"`
	QuantityText    string `json:"quantityText"`
	UnitSymbol      string `json:"unitSymbol"`
	ItemDescription string `json:"itemDescription"`
	PageSealed      bool   `json:"pageSealed"`
	SupersededBy    int    `json:"supersededBy"`
	SealTotalText   string `json:"sealTotalText,omitempty"`
}

func (s *Server) handleBook(w http.ResponseWriter, r *http.Request) {
	page := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("page")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a page number", raw))
			return
		}
		page = parsed
	}

	out := bookResponse{Records: []recordView{}, Pages: []mb.Page{}}
	s.store.Read(func(b *mb.Book) {
		sealed := map[int]bool{}
		supersededBy := map[int]int{}
		for _, record := range b.Records {
			if record.Kind == mb.KindSeal {
				sealed[record.Page] = true
			}
			if record.Supersedes != 0 {
				supersededBy[record.Supersedes] = record.Seq
			}
		}
		for _, record := range b.Records {
			if page != 0 && record.Page != page {
				continue
			}
			item, _ := b.FindItem(record.ItemCode)
			view := recordView{
				Record:          record,
				Line:            record.Line(),
				UnitSymbol:      record.Unit.Symbol(),
				ItemDescription: item.Description,
				PageSealed:      sealed[record.Page],
				SupersededBy:    supersededBy[record.Seq],
			}
			if record.Kind == mb.KindMeasurement || record.Kind == mb.KindDeduction {
				view.QuantityText = mb.FormatMicro(record.QtyMicro)
			}
			if record.Kind == mb.KindSeal {
				view.SealTotalText = mb.FormatMicro(record.SealTotalMicro)
			}
			out.Records = append(out.Records, view)
		}
		out.Pages = append(out.Pages, b.Pages()...)
		out.Head = b.Head()
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAbstract(w http.ResponseWriter, r *http.Request) {
	upTo, err := upToParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out mb.Abstract
	var failure error
	s.store.Read(func(b *mb.Book) { out, failure = b.AbstractAt(upTo) })
	if failure != nil {
		writeError(w, http.StatusInternalServerError, failure)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTrace(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.URL.Query().Get("item"))
	if code == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("say which item to trace"))
		return
	}
	upTo, err := upToParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out mb.Row
	var failure error
	s.store.Read(func(b *mb.Book) { out, failure = b.Trace(code, upTo) })
	if failure != nil {
		// A trace of an item that is not in the book is a miss, and it says so
		// rather than coming back as an empty, reassuring row.
		writeError(w, http.StatusNotFound, failure)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var out mb.Verification
	s.store.Read(func(b *mb.Book) { out = b.Verify() })
	writeJSON(w, http.StatusOK, out)
}

// ---------- exports ----------

func (s *Server) handleBookCSV(w http.ResponseWriter, r *http.Request) {
	s.exportCSV(w, r, "measurement-book.csv", func(b *mb.Book, upTo int) error { return b.WriteBookCSV(w) })
}

func (s *Server) handleAbstractCSV(w http.ResponseWriter, r *http.Request) {
	s.exportCSV(w, r, "abstract.csv", func(b *mb.Book, upTo int) error { return b.WriteAbstractCSV(w, upTo) })
}

func (s *Server) handleRACSV(w http.ResponseWriter, r *http.Request) {
	s.exportCSV(w, r, "ra-quantities.csv", func(b *mb.Book, upTo int) error { return b.WriteRAQuantitiesCSV(w, upTo) })
}

func (s *Server) handleTraceCSV(w http.ResponseWriter, r *http.Request) {
	s.exportCSV(w, r, "trace.csv", func(b *mb.Book, upTo int) error { return b.WriteTraceCSV(w, upTo) })
}

// exportCSV is the common shape of the four exports. The data file's name is
// never used for the download, and no identifier goes into the filename.
func (s *Server) exportCSV(w http.ResponseWriter, r *http.Request, filename string, write func(*mb.Book, int) error) {
	upTo, err := upToParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// book, and the operator downloads it again.
	s.store.Read(func(b *mb.Book) { _ = write(b, upTo) })
}

// ---------- writes ----------

type entryResponse struct {
	Record  recordView `json:"record"`
	Head    string     `json:"head"`
	Records int        `json:"records"`
}

func (s *Server) handleEntry(w http.ResponseWriter, r *http.Request) {
	var draft mb.Draft
	if err := decodeBody(r, &draft); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out entryResponse
	if err := s.store.Write(func(b *mb.Book) error {
		record, err := b.Append(draft, time.Now())
		if err != nil {
			return err
		}
		item, _ := b.FindItem(record.ItemCode)
		out.Record = recordView{
			Record: record, Line: record.Line(), UnitSymbol: record.Unit.Symbol(),
			ItemDescription: item.Description,
		}
		if record.Kind != mb.KindCancellation {
			out.Record.QuantityText = mb.FormatMicro(record.QtyMicro)
		}
		out.Head = b.Head()
		out.Records = len(b.Records)
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type sealRequest struct {
	Page int `json:"page"`
}

func (s *Server) handleSeal(w http.ResponseWriter, r *http.Request) {
	var in sealRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out entryResponse
	if err := s.store.Write(func(b *mb.Book) error {
		record, err := b.Seal(in.Page, time.Now())
		if err != nil {
			return err
		}
		out.Record = recordView{Record: record, SealTotalText: mb.FormatMicro(record.SealTotalMicro), PageSealed: true}
		out.Head = b.Head()
		out.Records = len(b.Records)
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type itemRequest struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	Unit        string `json:"unit"`
}

func (s *Server) handleAddItem(w http.ResponseWriter, r *http.Request) {
	var in itemRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved mb.Item
	if err := s.store.Write(func(b *mb.Book) error {
		item, err := b.AddItem(in.Code, in.Description, in.Unit)
		saved = item
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleAmendItem(w http.ResponseWriter, r *http.Request) {
	var in itemRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.Unit) != "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("an item's unit cannot be changed; it is what every entry already recorded against item %s meant", in.Code))
		return
	}
	var saved mb.Item
	if err := s.store.Write(func(b *mb.Book) error {
		item, err := b.AmendItemDescription(in.Code, in.Description)
		saved = item
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleRemoveItem drops a line of the schedule of quantities that has never
// been measured against. It cannot touch the book: an item with records against
// it is refused by the domain.
func (s *Server) handleRemoveItem(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("say which item to remove"))
		return
	}
	if err := s.store.Write(func(b *mb.Book) error { return b.RemoveItem(code) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": code})
}

func (s *Server) handlePutWork(w http.ResponseWriter, r *http.Request) {
	var in mb.Work
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *mb.Book) error {
		b.Work = mb.Work{
			Name:        strings.TrimSpace(in.Name),
			AgreementNo: strings.TrimSpace(in.AgreementNo),
			Department:  strings.TrimSpace(in.Department),
			MBNo:        strings.TrimSpace(in.MBNo),
			RecordedBy:  strings.TrimSpace(in.RecordedBy),
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

// upToParam reads the point in the book an abstract is being taken as at.
// Absent or nought means the whole book.
func upToParam(r *http.Request) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("upTo"))
	if raw == "" {
		return 0, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("%q is not a record number", raw)
	}
	return parsed, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
