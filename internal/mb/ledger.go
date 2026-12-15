package mb

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Work is what the book is for. None of it is a statutory field; it is the
// heading a contractor writes on the cover so the book can be identified.
type Work struct {
	Name        string `json:"name"`
	AgreementNo string `json:"agreementNo"`
	Department  string `json:"department"`
	MBNo        string `json:"mbNo"`
	RecordedBy  string `json:"recordedBy"`
}

// Item is one line of the agreement's schedule of quantities that measurements
// are recorded against. Code and Unit identify it; the unit is frozen once the
// item has been measured.
type Item struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	Unit        Unit   `json:"unit"`
}

// Book is the whole file: the heading, the items, and the chain of records.
//
// Records is append-only. Nothing in this package removes an element from it or
// changes one in place, and the hash chain over it means that anything editing
// the file by hand is reported by Verify, naming the record.
type Book struct {
	Work    Work     `json:"work"`
	Items   []Item   `json:"items"`
	Records []Record `json:"records"`
}

// New starts an empty book.
func New() *Book {
	return &Book{Items: []Item{}, Records: []Record{}}
}

// Normalise fills in the empty slices a hand-edited or partial file may be
// missing, so the rest of the package never has to test for nil.
func (b *Book) Normalise() {
	if b.Items == nil {
		b.Items = []Item{}
	}
	if b.Records == nil {
		b.Records = []Record{}
	}
}

// Head is the hash of the last record: the fingerprint of the whole book.
//
// Write it down somewhere outside this tool — on the signed page, in the site
// diary, in an e-mail to the engineer — each time you seal a page. See
// Verify for what that external note defends against and what it does not.
func (b *Book) Head() string {
	if len(b.Records) == 0 {
		return GenesisHash
	}
	return b.Records[len(b.Records)-1].Hash
}

// FindItem returns the item with this code.
func (b *Book) FindItem(code string) (Item, bool) {
	for _, item := range b.Items {
		if strings.EqualFold(item.Code, code) {
			return item, true
		}
	}
	return Item{}, false
}

// itemMeasured reports whether any record references the item.
func (b *Book) itemMeasured(code string) bool {
	for _, r := range b.Records {
		if r.ItemCode == code {
			return true
		}
	}
	return false
}

// AddItem puts a new line of the schedule of quantities into the book.
func (b *Book) AddItem(code, description, unitRaw string) (Item, error) {
	item := Item{Code: strings.TrimSpace(code), Description: strings.TrimSpace(description)}
	if item.Code == "" {
		return Item{}, errors.New("an item needs a code — the item number from the agreement")
	}
	if item.Description == "" {
		return Item{}, errors.New("an item needs a description")
	}
	if err := checkText("the item code", item.Code); err != nil {
		return Item{}, err
	}
	if err := checkText("the item description", item.Description); err != nil {
		return Item{}, err
	}
	if _, exists := b.FindItem(item.Code); exists {
		return Item{}, fmt.Errorf("item %s is already in this book", item.Code)
	}
	unit, err := ParseUnit(unitRaw)
	if err != nil {
		return Item{}, err
	}
	item.Unit = unit
	b.Items = append(b.Items, item)
	sort.SliceStable(b.Items, func(i, j int) bool { return b.Items[i].Code < b.Items[j].Code })
	return item, nil
}

// AmendItemDescription changes the wording of an item. The code and the unit
// cannot change once anything has been measured against the item: the unit
// decides what every earlier entry meant, and the code is what every earlier
// entry points at.
func (b *Book) AmendItemDescription(code, description string) (Item, error) {
	description = strings.TrimSpace(description)
	if description == "" {
		return Item{}, errors.New("an item needs a description")
	}
	if err := checkText("the item description", description); err != nil {
		return Item{}, err
	}
	for i := range b.Items {
		if strings.EqualFold(b.Items[i].Code, code) {
			b.Items[i].Description = description
			return b.Items[i], nil
		}
	}
	return Item{}, fmt.Errorf("item %s is not in this book", code)
}

// RemoveItem drops an item that has never been measured against. An item with
// records against it stays for good — removing it would orphan entries that
// cannot themselves be removed.
func (b *Book) RemoveItem(code string) error {
	for i, item := range b.Items {
		if !strings.EqualFold(item.Code, code) {
			continue
		}
		if b.itemMeasured(item.Code) {
			return fmt.Errorf("item %s has measurements recorded against it and cannot be removed; this book has no delete path", item.Code)
		}
		b.Items = append(b.Items[:i], b.Items[i+1:]...)
		return nil
	}
	return fmt.Errorf("item %s is not in this book", code)
}

// ---------- pages ----------

// Page is the state of one measurement book page.
type Page struct {
	Number     int    `json:"number"`
	Entries    int    `json:"entries"`
	Sealed     bool   `json:"sealed"`
	SealedAt   string `json:"sealedAt,omitempty"`
	TotalLines int    `json:"totalLines"`
}

// LastPage is the highest page number used, or nought if the book is empty.
func (b *Book) LastPage() int {
	last := 0
	for _, r := range b.Records {
		if r.Page > last {
			last = r.Page
		}
	}
	return last
}

// PageSealed reports whether a page has been closed.
func (b *Book) PageSealed(page int) bool {
	for _, r := range b.Records {
		if r.Kind == KindSeal && r.Page == page {
			return true
		}
	}
	return false
}

// pageEntryCount is the number of measurement lines physically on a page.
func (b *Book) pageEntryCount(page int) int {
	count := 0
	for _, r := range b.Records {
		if r.Page == page && r.Kind != KindSeal {
			count++
		}
	}
	return count
}

// pageTotal is the page's own total, as recorded: the signed sum of the lines
// written on it, taking no notice of whether a later page has superseded any of
// them. That is what a seal attests, and it is why it never changes.
func (b *Book) pageTotal(page int) (Micro, error) {
	var total Micro
	var err error
	for _, r := range b.Records {
		if r.Page == page && r.Kind != KindSeal {
			if total, err = AddMicro(total, r.QtyMicro); err != nil {
				return 0, err
			}
		}
	}
	return total, nil
}

// Pages lists every page in the book in order.
func (b *Book) Pages() []Page {
	seen := map[int]*Page{}
	order := []int{}
	for _, r := range b.Records {
		page, ok := seen[r.Page]
		if !ok {
			page = &Page{Number: r.Page}
			seen[r.Page] = page
			order = append(order, r.Page)
		}
		if r.Kind == KindSeal {
			page.Sealed = true
			page.SealedAt = r.RecordedAt
			continue
		}
		page.Entries++
		page.TotalLines++
	}
	sort.Ints(order)
	out := make([]Page, 0, len(order))
	for _, number := range order {
		out = append(out, *seen[number])
	}
	return out
}

// CurrentPage is the page an entry would go on if the writer does not say:
// the last page if it is still open, otherwise the next one.
func (b *Book) CurrentPage() int {
	last := b.LastPage()
	if last == 0 {
		return 1
	}
	if b.PageSealed(last) {
		return last + 1
	}
	return last
}

// ---------- recording ----------

// Draft is a measurement line as the interface sends it: every figure as the
// text that was typed, never as a number. A JSON number would arrive here as a
// binary float, and 0.1 of a metre is not representable in one.
type Draft struct {
	Kind       Kind   `json:"kind"`
	Page       int    `json:"page"` // 0 means the current page
	ItemCode   string `json:"itemCode"`
	Nos        string `json:"nos"`
	L          string `json:"l"`
	B          string `json:"b"`
	D          string `json:"d"`
	Location   string `json:"location"`
	MeasuredOn string `json:"measuredOn"`
	MeasuredBy string `json:"measuredBy"`
	Remark     string `json:"remark"`
	Supersedes int    `json:"supersedes"`
}

// Append writes one record into the book and chains it.
//
// Everything is checked before anything is appended, so a refused entry leaves
// the book exactly as it was. There is no counterpart to this method: nothing
// updates a record and nothing removes one.
func (b *Book) Append(draft Draft, now time.Time) (Record, error) {
	record, err := b.prepare(draft, now)
	if err != nil {
		return Record{}, err
	}
	record.PrevHash = b.Head()
	record.Hash = ComputeHash(record.PrevHash, record)
	b.Records = append(b.Records, record)
	return record, nil
}

func (b *Book) prepare(draft Draft, now time.Time) (Record, error) {
	record := Record{
		Seq:        len(b.Records) + 1,
		Kind:       draft.Kind,
		Location:   strings.TrimSpace(draft.Location),
		MeasuredBy: strings.TrimSpace(draft.MeasuredBy),
		Remark:     strings.TrimSpace(draft.Remark),
		Supersedes: draft.Supersedes,
		RecordedAt: now.Format(time.RFC3339),
	}

	switch record.Kind {
	case KindMeasurement, KindDeduction, KindCancellation:
	case KindSeal:
		return Record{}, errors.New("a page is closed with the seal operation, not by writing a seal as an entry")
	case "":
		return Record{}, errors.New("say whether this is a measurement, a deduction or a cancellation")
	default:
		return Record{}, fmt.Errorf("%q is not something this book records", record.Kind)
	}

	for field, value := range map[string]string{
		"the location": record.Location,
		"the measurer": record.MeasuredBy,
		"the remark":   record.Remark,
	} {
		if err := checkText(field, value); err != nil {
			return Record{}, err
		}
	}

	measuredOn, err := ParseDate(draft.MeasuredOn)
	if err != nil {
		return Record{}, err
	}
	if measuredOn == "" {
		return Record{}, errors.New("give the date the work was measured on site; it is recorded separately from the moment this entry is written")
	}
	record.MeasuredOn = measuredOn

	// The page. Entries go on the page that is open, or on the next one; a
	// sealed page takes nothing, and page numbers never skip.
	current := b.CurrentPage()
	record.Page = draft.Page
	if record.Page == 0 {
		record.Page = current
	}
	switch {
	case record.Page < 1:
		return Record{}, fmt.Errorf("page %d: pages are numbered from 1", record.Page)
	case b.PageSealed(record.Page):
		return Record{}, fmt.Errorf("page %d is sealed. Nothing can be added to a sealed page — record the correction on page %d and have it supersede the entry that was wrong", record.Page, current)
	case record.Page != current:
		return Record{}, fmt.Errorf("page %d is not the page this book is on; entries go on page %d, or seal it first to start page %d", record.Page, current, current+1)
	}
	record.Entry = b.pageEntryCount(record.Page) + 1

	// What it supersedes.
	var superseded Record
	if record.Supersedes != 0 {
		superseded, err = b.supersedable(record.Supersedes)
		if err != nil {
			return Record{}, err
		}
	} else if record.Kind == KindCancellation {
		return Record{}, errors.New("a cancellation must name the entry it withdraws")
	}

	// The item and the measurement line.
	if record.Kind == KindCancellation {
		record.ItemCode = superseded.ItemCode
		record.Unit = superseded.Unit
		if strings.TrimSpace(draft.Nos+draft.L+draft.B+draft.D) != "" {
			return Record{}, errors.New("a cancellation withdraws an entry and measures nothing; leave nos, L, B and D blank")
		}
		if record.Remark == "" {
			return Record{}, errors.New("say why the entry is being withdrawn; a cancellation with no reason is not auditable")
		}
		return record, nil
	}

	code := strings.TrimSpace(draft.ItemCode)
	if code == "" {
		return Record{}, errors.New("say which item of the agreement this measurement is against")
	}
	item, ok := b.FindItem(code)
	if !ok {
		return Record{}, fmt.Errorf("item %s is not in this book; add it to the schedule of quantities first", code)
	}
	if record.Supersedes != 0 && !strings.EqualFold(superseded.ItemCode, item.Code) {
		return Record{}, fmt.Errorf("entry %d on page %d is against item %s; a correction cannot move the quantity to item %s — cancel it and record a fresh measurement",
			superseded.Entry, superseded.Page, superseded.ItemCode, item.Code)
	}
	record.ItemCode = item.Code
	record.Unit = item.Unit

	dims, err := ParseDimensions(item.Unit, draft.Nos, draft.L, draft.B, draft.D)
	if err != nil {
		return Record{}, err
	}
	record.Dims = dims

	quantity, err := dims.Quantity(item.Unit)
	if err != nil {
		return Record{}, err
	}
	if record.Kind == KindDeduction {
		quantity = -quantity
	}
	record.QtyMicro = quantity
	return record, nil
}

// supersedable finds the record a correction or cancellation points at and
// checks it can still be superseded.
func (b *Book) supersedable(seq int) (Record, error) {
	if seq < 1 || seq > len(b.Records) {
		return Record{}, fmt.Errorf("there is no entry %d in this book", seq)
	}
	target := b.Records[seq-1]
	if target.Kind == KindSeal {
		return Record{}, fmt.Errorf("entry %d is a page seal; a seal cannot be superseded", seq)
	}
	for _, r := range b.Records {
		if r.Supersedes == seq {
			return Record{}, fmt.Errorf("entry %d on page %d has already been superseded by entry %d on page %d; supersede that one instead",
				target.Entry, target.Page, r.Entry, r.Page)
		}
	}
	return target, nil
}

// Seal closes a page. Nothing more can be written on it afterwards, and the
// seal records how many lines were on it and what they totalled, so the verify
// operation can re-derive both and report a page that no longer matches its own
// seal.
func (b *Book) Seal(page int, now time.Time) (Record, error) {
	if page < 1 {
		return Record{}, fmt.Errorf("page %d: pages are numbered from 1", page)
	}
	if b.PageSealed(page) {
		return Record{}, fmt.Errorf("page %d is already sealed", page)
	}
	entries := b.pageEntryCount(page)
	if entries == 0 {
		return Record{}, fmt.Errorf("page %d has no measurements recorded on it; there is nothing to seal", page)
	}
	total, err := b.pageTotal(page)
	if err != nil {
		return Record{}, err
	}
	record := Record{
		Seq:            len(b.Records) + 1,
		Kind:           KindSeal,
		Page:           page,
		SealEntries:    entries,
		SealTotalMicro: total,
		RecordedAt:     now.Format(time.RFC3339),
	}
	record.PrevHash = b.Head()
	record.Hash = ComputeHash(record.PrevHash, record)
	b.Records = append(b.Records, record)
	return record, nil
}
