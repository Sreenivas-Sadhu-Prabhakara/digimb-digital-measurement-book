// Package mb is the Measurement Book: an append-only, hash-chained register of
// site measurements, and the abstract that is replayed from it.
//
// Nothing in this package uses a binary floating-point number. A measurement
// becomes a quantity, a quantity becomes money on a running-account bill, and
// 0.1 + 0.2 must not be 0.30000000000000004 anywhere on that path.
package mb

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// The two exact scales this tool records in.
//
// Dimensions are metres to exactly three decimal places, held as whole
// millimetres. Three places, not two, because a layer thickness is routinely
// 75 mm or 150 mm and two places cannot write either of them.
//
// Quantities are the item's own unit to exactly six decimal places, held as
// whole millionths of that unit ("micro-units"). Six places is far finer than
// any department bills to; it exists so that the rounding happens once, in a
// stated place, rather than wherever a sum happens to land.
const (
	MMPerMetre   = 1000
	MicroPerUnit = 1_000_000

	// DimensionDecimals and QuantityDecimals are the two figures above, stated
	// once so the interface and the exports can print them rather than repeat
	// them.
	DimensionDecimals = 3
	QuantityDecimals  = 6

	// BillingDecimals is how a quantity is presented for a running-account
	// bill. The exact six-place figure is always shown beside it.
	BillingDecimals = 2
)

// Limits. A single measurement line longer than a kilometre, or with a count
// above a million, is a typing mistake rather than a measurement, and refusing
// it keeps every product below the point where int64 arithmetic could silently
// wrap.
const (
	MaxDimensionMM = 1_000_000 // 1000.000 m
	MaxNos         = 1_000_000
	MaxQtyMicro    = Micro(1_000_000_000_000_000) // 1e9 units
)

// Micro is a quantity in millionths of an item's unit — cubic metres, square
// metres, metres or numbers, whichever the item is measured in. The unit is
// never carried by this type: it is carried by the item, and an entry whose
// unit does not match its item's unit is refused, so the two cannot be mixed.
type Micro int64

// ParseMetres reads a dimension typed in metres and returns whole millimetres.
//
// It refuses rather than rounds. A length typed as 2.3456 m is a question —
// did the measurer mean 2.346 or 2.345? — and this tool will not answer it on
// their behalf in a book that cannot afterwards be edited.
//
// Zero is refused too. A dimension of zero is not a measurement of nothing; it
// is a field somebody left at nought. Work that was not measured is recorded by
// not making an entry, and the abstract then says so in words.
func ParseMetres(field, raw string) (int64, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, fmt.Errorf("%s is blank", field)
	}
	if strings.HasPrefix(text, "-") {
		return 0, fmt.Errorf("%s cannot be negative — record a deduction as a deduction entry, not as a negative length", field)
	}
	if strings.HasPrefix(text, "+") {
		text = text[1:]
	}

	whole, frac, _ := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if len(frac) > DimensionDecimals {
		return 0, fmt.Errorf("%s is given to %d decimal places; this book records metres to %d (millimetres). Round it yourself and type the figure you are prepared to sign",
			field, len(frac), DimensionDecimals)
	}
	if !allDigits(whole) || !allDigits(frac) {
		return 0, fmt.Errorf("%s: %q is not a measurement in metres", field, raw)
	}
	metres, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || metres > MaxDimensionMM/MMPerMetre {
		return 0, fmt.Errorf("%s: %q is longer than this book will record (%d m)", field, raw, MaxDimensionMM/MMPerMetre)
	}
	mm := metres * MMPerMetre
	for i := 0; i < DimensionDecimals; i++ {
		digit := int64(0)
		if i < len(frac) {
			digit = int64(frac[i] - '0')
		}
		mm += digit * pow10(DimensionDecimals-1-i)
	}
	if mm == 0 {
		return 0, fmt.Errorf("%s is zero. A dimension of zero is not a measurement — leave the work unrecorded instead, and the abstract will report it as not measured", field)
	}
	if mm > MaxDimensionMM {
		return 0, fmt.Errorf("%s: %q is longer than this book will record (%d m)", field, raw, MaxDimensionMM/MMPerMetre)
	}
	return mm, nil
}

// ParseNos reads the count at the head of a measurement line.
func ParseNos(raw string) (int64, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, errors.New("nos is blank — a measurement line needs a count, which is 1 for a single item")
	}
	nos, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("nos: %q is not a whole number", raw)
	}
	if nos < 1 {
		return 0, fmt.Errorf("nos is %d; a measurement line counts at least one", nos)
	}
	if nos > MaxNos {
		return 0, fmt.Errorf("nos is %d, above the %d this book will record on one line — split it across lines", nos, MaxNos)
	}
	return nos, nil
}

// FormatMM prints whole millimetres as metres to three places.
func FormatMM(mm int64) string { return formatScaled(mm, DimensionDecimals) }

// FormatMicro prints a quantity to the six places it is held in.
func FormatMicro(q Micro) string { return formatScaled(int64(q), QuantityDecimals) }

// FormatBilling prints a quantity to the two places a bill is written in,
// rounded half-up away from zero. This is a presentation of the exact figure
// and never replaces it: both are shown together everywhere the tool prints a
// billing quantity.
func FormatBilling(q Micro) string {
	divisor := pow10(QuantityDecimals - BillingDecimals)
	negative := q < 0
	magnitude := int64(q)
	if negative {
		magnitude = -magnitude
	}
	rounded := (magnitude + divisor/2) / divisor
	if negative {
		rounded = -rounded
	}
	return formatScaled(rounded, BillingDecimals)
}

// AddMicro sums two quantities and refuses to wrap. An abstract that silently
// overflowed would be the worst failure this tool could have.
func AddMicro(a, b Micro) (Micro, error) {
	sum := a + b
	if (b > 0 && sum < a) || (b < 0 && sum > a) {
		return 0, errors.New("the quantities in this book have grown past what it can total; this is a bug, not a measurement")
	}
	return sum, nil
}

// quantityFromProduct turns an exact integer product of millimetre dimensions
// into micro-units of the item's unit, dividing by divisor and rounding
// half-up away from zero.
//
// The product is taken in math/big because nos × L × B × D in millimetres can
// exceed what an int64 holds long before it exceeds what a contractor might
// plausibly type. The result is then checked back into int64 range.
func quantityFromProduct(factors []int64, divisor int64) (Micro, error) {
	product := big.NewInt(1)
	for _, f := range factors {
		product.Mul(product, big.NewInt(f))
	}
	if divisor > 1 {
		half := big.NewInt(divisor / 2)
		product.Add(product, half)
		product.Div(product, big.NewInt(divisor))
	}
	if !product.IsInt64() || Micro(product.Int64()) > MaxQtyMicro {
		return 0, fmt.Errorf("that line works out above the largest quantity this book will record (%s units)", FormatMicro(MaxQtyMicro))
	}
	return Micro(product.Int64()), nil
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func pow10(n int) int64 {
	out := int64(1)
	for i := 0; i < n; i++ {
		out *= 10
	}
	return out
}

// formatScaled prints a fixed-point integer with the given number of decimal
// places, keeping the trailing zeros. A measurement book shows 2.500, not 2.5:
// the places say how finely it was measured.
func formatScaled(value int64, decimals int) string {
	negative := value < 0
	if negative {
		value = -value
	}
	divisor := pow10(decimals)
	whole := value / divisor
	frac := value % divisor
	out := strconv.FormatInt(whole, 10)
	if decimals > 0 {
		out += "." + fmt.Sprintf("%0*d", decimals, frac)
	}
	if negative {
		out = "-" + out
	}
	return out
}
