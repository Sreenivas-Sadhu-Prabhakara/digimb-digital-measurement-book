package mb

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Kind is what a record in the book is.
//
// There is no "edit" and no "delete". A measurement that was wrong is answered
// by a later record that supersedes it and says so on the page — which is what
// striking through an entry and re-measuring does in a paper book, except that
// here the original is still legible.
type Kind string

const (
	// KindMeasurement adds quantity: work measured and recorded.
	KindMeasurement Kind = "measurement"
	// KindDeduction takes quantity away: an opening, a void, a lift that is
	// not paid for. Its quantity is held negative.
	KindDeduction Kind = "deduction"
	// KindCancellation withdraws an earlier record and adds nothing. It must
	// name the record it supersedes.
	KindCancellation Kind = "cancellation"
	// KindSeal closes a page. Nothing can be recorded on a page after it is
	// sealed; a mistake found later is corrected on a later page.
	KindSeal Kind = "seal"
)

// Kinds that carry a measurement line.
func (k Kind) measures() bool { return k == KindMeasurement || k == KindDeduction }

// Date is a calendar date in YYYY-MM-DD, used for the day the measurement was
// taken on site. It is deliberately separate from RecordedAt, the moment the
// entry went into the book: an auditor reading a book needs to see both, and a
// tool that blurs them is a tool that cannot show when a back-dated entry was
// actually typed.
type Date string

// ParseDate checks a date and returns it normalised.
func ParseDate(raw string) (Date, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", nil
	}
	parsed, err := time.Parse("2006-01-02", text)
	if err != nil {
		return "", fmt.Errorf("%q is not a date in YYYY-MM-DD form", raw)
	}
	return Date(parsed.Format("2006-01-02")), nil
}

// Today is the local date, used as the default measurement date.
func Today() Date { return Date(time.Now().Format("2006-01-02")) }

// Record is one line of the measurement book, or one page seal. Every field
// that carries meaning goes into the hash, so changing any of them in the data
// file breaks the chain at that record and the verify operation names it.
type Record struct {
	Seq   int  `json:"seq"`   // position in the book, from 1, gap-free, never reused
	Kind  Kind `json:"kind"`  //
	Page  int  `json:"page"`  // measurement book page number, from 1, gap-free
	Entry int  `json:"entry"` // entry number within the page, from 1; 0 on a seal

	ItemCode   string     `json:"itemCode,omitempty"`
	Unit       Unit       `json:"unit,omitempty"`
	Dims       Dimensions `json:"dims"`
	QtyMicro   Micro      `json:"qtyMicro"`             // signed; nought on a cancellation or a seal
	Supersedes int        `json:"supersedes,omitempty"` // Seq of the record this one replaces

	Location   string `json:"location,omitempty"` // where on site: chainage, room, grid line
	MeasuredOn Date   `json:"measuredOn,omitempty"`
	MeasuredBy string `json:"measuredBy,omitempty"`
	Remark     string `json:"remark,omitempty"`

	// RecordedAt is when this record was written into the book, to the second,
	// in RFC 3339. It is set by the tool and is not the measurer's to choose.
	RecordedAt string `json:"recordedAt"`

	// A seal attests what was physically on the page when it was closed. The
	// figures are re-derived by the verify operation and compared, so a seal
	// that no longer matches its page is itself tamper evidence.
	SealEntries    int   `json:"sealEntries,omitempty"`
	SealTotalMicro Micro `json:"sealTotalMicro,omitempty"`

	PrevHash string `json:"prevHash"`
	Hash     string `json:"hash"`
}

// Quantity is the signed quantity this record contributes, in micro-units.
func (r Record) Quantity() Micro { return r.QtyMicro }

// Line prints the measurement line for a page or an export.
func (r Record) Line() string {
	if !r.Kind.measures() {
		return ""
	}
	return r.Dims.Line(r.Unit)
}

// canonical renders every meaningful field of the record in a fixed order. It
// excludes PrevHash and Hash: the previous hash is mixed in separately by
// ComputeHash, and a record cannot sign its own signature.
//
// Fields are separated by the unit-separator byte, which is refused in any text
// a user types (see checkText), so no combination of location and remark can be
// arranged to collide with a different record.
func (r Record) canonical() string {
	fields := []string{
		strconv.Itoa(r.Seq),
		string(r.Kind),
		strconv.Itoa(r.Page),
		strconv.Itoa(r.Entry),
		r.ItemCode,
		string(r.Unit),
		strconv.FormatInt(r.Dims.Nos, 10),
		strconv.FormatInt(r.Dims.LMM, 10),
		strconv.FormatInt(r.Dims.BMM, 10),
		strconv.FormatInt(r.Dims.DMM, 10),
		strconv.FormatInt(int64(r.QtyMicro), 10),
		strconv.Itoa(r.Supersedes),
		r.Location,
		string(r.MeasuredOn),
		r.MeasuredBy,
		r.Remark,
		r.RecordedAt,
		strconv.Itoa(r.SealEntries),
		strconv.FormatInt(int64(r.SealTotalMicro), 10),
	}
	return strings.Join(fields, "\x1f")
}

// ComputeHash is the chain: SHA-256 over the previous record's hash and this
// record's canonical content. The first record's previous hash is GenesisHash.
func ComputeHash(prevHash string, r Record) string {
	sum := sha256.Sum256([]byte(prevHash + "\x1e" + r.canonical()))
	return hex.EncodeToString(sum[:])
}

// GenesisHash stands in for the previous hash of the first record, so that
// record is chained to something fixed rather than to an empty string that any
// other first record would also chain to.
const GenesisHash = "digimb/measurement-book/v1"

// checkText refuses control characters in anything a user types. They have no
// place in a measurement book, they break CSV and terminal output, and the
// field separator used by the hash is one of them.
func checkText(field, value string) error {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%s contains a control character; a measurement book takes plain text", field)
		}
	}
	return nil
}
