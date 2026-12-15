package mb

import (
	"fmt"
	"sort"
	"strings"
)

// Unit is how an item is measured and billed. It decides which of nos, L, B and
// D a measurement line must carry, and it is frozen on an item the moment the
// first entry is recorded against it — changing it afterwards would silently
// change what every earlier entry meant.
type Unit string

const (
	UnitCum Unit = "cum" // cubic metre  — nos × L × B × D
	UnitSqm Unit = "sqm" // square metre — nos × L × B
	UnitRm  Unit = "rm"  // running metre — nos × L
	UnitNos Unit = "nos" // number       — nos
)

// UnitInfo describes a unit for the interface, so the form knows which boxes to
// show and the exports know what to print in the unit column.
type UnitInfo struct {
	Code    Unit   `json:"code"`
	Symbol  string `json:"symbol"`
	Label   string `json:"label"`
	Formula string `json:"formula"`
	NeedsL  bool   `json:"needsL"`
	NeedsB  bool   `json:"needsB"`
	NeedsD  bool   `json:"needsD"`
}

var unitTable = []UnitInfo{
	{UnitCum, "cum", "Cubic metre — volume", "nos × L × B × D", true, true, true},
	{UnitSqm, "sqm", "Square metre — area", "nos × L × B", true, true, false},
	{UnitRm, "rm", "Running metre — length", "nos × L", true, false, false},
	{UnitNos, "nos", "Number — count", "nos", false, false, false},
}

// Units lists every unit this book records in, in the order the interface shows
// them.
func Units() []UnitInfo {
	out := make([]UnitInfo, len(unitTable))
	copy(out, unitTable)
	return out
}

// Info returns the description of a unit.
func (u Unit) Info() (UnitInfo, bool) {
	for _, info := range unitTable {
		if info.Code == u {
			return info, true
		}
	}
	return UnitInfo{}, false
}

// Symbol is what goes in a unit column.
func (u Unit) Symbol() string {
	if info, ok := u.Info(); ok {
		return info.Symbol
	}
	return string(u)
}

// ParseUnit reads a unit from the interface or from an item definition.
func ParseUnit(raw string) (Unit, error) {
	text := Unit(strings.ToLower(strings.TrimSpace(raw)))
	if _, ok := text.Info(); ok {
		return text, nil
	}
	names := make([]string, 0, len(unitTable))
	for _, info := range unitTable {
		names = append(names, string(info.Code))
	}
	sort.Strings(names)
	return "", fmt.Errorf("%q is not a unit this book records; it records %s", raw, strings.Join(names, ", "))
}

// Dimensions are one measurement line exactly as it was written: the count and
// the three dimensions in whole millimetres.
//
// A dimension of zero means the dimension was not recorded. There is no
// ambiguity in that, because a dimension typed as zero is refused — see
// ParseMetres — so nought can only ever mean "this unit has no such dimension".
type Dimensions struct {
	Nos int64 `json:"nos"`
	LMM int64 `json:"lmm"`
	BMM int64 `json:"bmm"`
	DMM int64 `json:"dmm"`
}

// ParseDimensions reads a measurement line as it was typed and checks it
// against the unit. Dimensions the unit does not use must be left out; a
// breadth typed against a running-metre item is refused rather than ignored,
// because ignoring it would print a quantity the measurer did not intend.
func ParseDimensions(unit Unit, nos, l, b, d string) (Dimensions, error) {
	info, ok := unit.Info()
	if !ok {
		return Dimensions{}, fmt.Errorf("%q is not a unit this book records", unit)
	}
	var dims Dimensions
	var err error
	if dims.Nos, err = ParseNos(nos); err != nil {
		return Dimensions{}, err
	}
	for _, field := range []struct {
		name   string
		raw    string
		needed bool
		into   *int64
	}{
		{"length (L)", l, info.NeedsL, &dims.LMM},
		{"breadth (B)", b, info.NeedsB, &dims.BMM},
		{"depth or height (D)", d, info.NeedsD, &dims.DMM},
	} {
		given := strings.TrimSpace(field.raw) != ""
		switch {
		case field.needed && !given:
			return Dimensions{}, fmt.Errorf("%s is required for an item measured in %s (%s)", field.name, unit.Symbol(), info.Formula)
		case !field.needed && given:
			return Dimensions{}, fmt.Errorf("%s was given, but an item measured in %s is %s — leave it blank", field.name, unit.Symbol(), info.Formula)
		case !field.needed:
			continue
		}
		value, err := ParseMetres(field.name, field.raw)
		if err != nil {
			return Dimensions{}, err
		}
		*field.into = value
	}
	return dims, nil
}

// Quantity works out nos × L × B × D for the unit, exactly.
//
// Only a volume needs rounding: cubic millimetres convert to millionths of a
// cubic metre by dividing by a thousand. That one division rounds half-up away
// from zero, once, here — never again further down. Areas, lengths and counts
// convert exactly and are never rounded at all.
func (d Dimensions) Quantity(unit Unit) (Micro, error) {
	switch unit {
	case UnitCum:
		return quantityFromProduct([]int64{d.Nos, d.LMM, d.BMM, d.DMM}, 1000)
	case UnitSqm:
		return quantityFromProduct([]int64{d.Nos, d.LMM, d.BMM}, 1)
	case UnitRm:
		return quantityFromProduct([]int64{d.Nos, d.LMM, 1000}, 1)
	case UnitNos:
		return quantityFromProduct([]int64{d.Nos, MicroPerUnit}, 1)
	}
	return 0, fmt.Errorf("%q is not a unit this book records", unit)
}

// Line prints the measurement line the way a measurement book page reads it,
// with the dimensions the unit does not use left out.
func (d Dimensions) Line(unit Unit) string {
	parts := []string{fmt.Sprintf("%d", d.Nos)}
	if d.LMM != 0 {
		parts = append(parts, FormatMM(d.LMM))
	}
	if d.BMM != 0 {
		parts = append(parts, FormatMM(d.BMM))
	}
	if d.DMM != 0 {
		parts = append(parts, FormatMM(d.DMM))
	}
	return strings.Join(parts, " × ")
}
