package mb

import (
	"math"
	"strings"
	"testing"
)

func TestParseMetres(t *testing.T) {
	cases := []struct {
		name   string
		raw    string
		wantMM int64
		errIs  string
	}{
		{"whole metres", "10", 10000, ""},
		{"one place", "2.5", 2500, ""},
		{"two places", "2.50", 2500, ""},
		{"three places", "2.505", 2505, ""},
		{"a 75 mm layer, which two places cannot write", "0.075", 75, ""},
		{"a 150 mm layer", "0.150", 150, ""},
		{"leading dot", ".4", 400, ""},
		{"plus sign", "+1.200", 1200, ""},
		{"spaces around", "  3.000 ", 3000, ""},
		{"one millimetre", "0.001", 1, ""},
		{"the longest line the book takes", "1000", 1000000, ""},

		{"four places is refused, not rounded", "2.3456", 0, "decimal places"},
		{"zero is refused", "0", 0, "zero"},
		{"zero to three places is refused", "0.000", 0, "zero"},
		{"blank", "", 0, "blank"},
		{"negative", "-2.000", 0, "cannot be negative"},
		{"not a number", "two", 0, "not a measurement"},
		{"units in the box", "2.5 m", 0, "not a measurement"},
		{"comma grouping", "1,200", 0, "not a measurement"},
		{"longer than the book takes", "1000.001", 0, "longer than"},
		{"far longer than the book takes", "99999", 0, "longer than"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseMetres("length (L)", tc.raw)
			if tc.errIs != "" {
				if err == nil {
					t.Fatalf("ParseMetres(%q) = %d, want an error about %q", tc.raw, got, tc.errIs)
				}
				if !strings.Contains(err.Error(), tc.errIs) {
					t.Fatalf("ParseMetres(%q) error = %q, want it to mention %q", tc.raw, err, tc.errIs)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMetres(%q): %v", tc.raw, err)
			}
			if got != tc.wantMM {
				t.Fatalf("ParseMetres(%q) = %d mm, want %d mm", tc.raw, got, tc.wantMM)
			}
		})
	}
}

func TestParseNos(t *testing.T) {
	cases := []struct {
		raw   string
		want  int64
		errIs string
	}{
		{"1", 1, ""},
		{"42", 42, ""},
		{" 7 ", 7, ""},
		{"", 0, "blank"},
		{"0", 0, "at least one"},
		{"-3", 0, "at least one"},
		{"2.5", 0, "not a whole number"},
		{"1000001", 0, "above the"},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := ParseNos(tc.raw)
			if tc.errIs != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errIs) {
					t.Fatalf("ParseNos(%q) = %d, %v; want an error about %q", tc.raw, got, err, tc.errIs)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("ParseNos(%q) = %d, %v; want %d", tc.raw, got, err, tc.want)
			}
		})
	}
}

// The volume division by a thousand is the only rounding in this tool. These
// are its boundaries: a quantity here becomes money on a running-account bill.
func TestVolumeRoundingIsHalfUp(t *testing.T) {
	cases := []struct {
		name    string
		dims    Dimensions
		wantQty Micro
	}{
		// nos × L × B × D in millimetres, divided by 1000 to reach millionths
		// of a cubic metre.
		{"exactly a half rounds up", Dimensions{1, 1, 1, 1500}, 2},    // 1500 mm³ → 1.5 → 2
		{"a half above rounds up", Dimensions{1, 1, 1, 2500}, 3},      // 2500 → 2.5 → 3
		{"below a half rounds down", Dimensions{1, 1, 1, 1499}, 1},    // 1.499 → 1
		{"just above a half rounds up", Dimensions{1, 1, 1, 1501}, 2}, // 1.501 → 2
		{"the smallest half rounds up", Dimensions{1, 1, 1, 500}, 1},  // 0.5 → 1
		{"below the smallest half rounds to nought", Dimensions{1, 1, 1, 499}, 0},
		{"exact thousands never round", Dimensions{1, 1, 1, 3000}, 3},
		{"a real bed of concrete", Dimensions{1, 10000, 1200, 100}, 1_200_000},          // 1.200000 cum
		{"a real footing, four of them", Dimensions{4, 1500, 1500, 300}, 2_700_000},     // 2.700000 cum
		{"a 75 mm layer over a road panel", Dimensions{1, 50000, 3750, 75}, 14_062_500}, // 14.062500 cum
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.dims.Quantity(UnitCum)
			if err != nil {
				t.Fatalf("Quantity: %v", err)
			}
			if got != tc.wantQty {
				t.Fatalf("Quantity = %d (%s), want %d (%s)", got, FormatMicro(got), tc.wantQty, FormatMicro(tc.wantQty))
			}
		})
	}
}

func TestAreaLengthAndCountAreExact(t *testing.T) {
	cases := []struct {
		name string
		unit Unit
		dims Dimensions
		want string
	}{
		{"an area", UnitSqm, Dimensions{Nos: 1, LMM: 10000, BMM: 1200}, "12.000000"},
		{"an area with an odd breadth", UnitSqm, Dimensions{Nos: 3, LMM: 1234, BMM: 567}, "2.099034"},
		{"a length", UnitRm, Dimensions{Nos: 1, LMM: 12345}, "12.345000"},
		{"a count", UnitNos, Dimensions{Nos: 17}, "17.000000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.dims.Quantity(tc.unit)
			if err != nil {
				t.Fatalf("Quantity: %v", err)
			}
			if FormatMicro(got) != tc.want {
				t.Fatalf("Quantity = %s, want %s", FormatMicro(got), tc.want)
			}
		})
	}
}

func TestFormatBillingRoundsHalfUpAndKeepsSign(t *testing.T) {
	cases := []struct {
		qty  Micro
		want string
	}{
		{1_200_000, "1.20"},
		{14_062_500, "14.06"}, // 14.0625 → 14.06, the five rounds the sixth place
		{1_005_000, "1.01"},   // .005 at the third place rounds up
		{1_004_999, "1.00"},   //
		{-1_005_000, "-1.01"}, // away from zero, both ways
		{-1_004_999, "-1.00"}, //
		{0, "0.00"},           //
		{2_999_999, "3.00"},   //
	}
	for _, tc := range cases {
		t.Run(FormatMicro(tc.qty), func(t *testing.T) {
			if got := FormatBilling(tc.qty); got != tc.want {
				t.Fatalf("FormatBilling(%s) = %s, want %s", FormatMicro(tc.qty), got, tc.want)
			}
		})
	}
}

func TestQuantityRefusesAnImpossiblyLargeLine(t *testing.T) {
	// Each dimension is inside the book's limit; their product is not. Taken in
	// an int64 this would wrap and print a plausible, wrong, smaller number.
	dims := Dimensions{Nos: MaxNos, LMM: MaxDimensionMM, BMM: MaxDimensionMM, DMM: MaxDimensionMM}
	if got, err := dims.Quantity(UnitCum); err == nil {
		t.Fatalf("Quantity = %d, want a refusal rather than a wrapped number", got)
	}
}

func TestAddMicroRefusesToWrap(t *testing.T) {
	if _, err := AddMicro(1<<62, 1<<62); err == nil {
		t.Fatal("AddMicro wrapped silently")
	}
	if _, err := AddMicro(math.MinInt64, -1); err == nil {
		t.Fatal("AddMicro wrapped silently going negative")
	}
	got, err := AddMicro(1_200_000, -200_000)
	if err != nil || got != 1_000_000 {
		t.Fatalf("AddMicro = %d, %v; want 1000000", got, err)
	}
}

func TestFormatKeepsTrailingZeros(t *testing.T) {
	// 2.500 and 2.5 are not the same statement about how finely something was
	// measured, and a measurement book shows the places.
	if got := FormatMM(2500); got != "2.500" {
		t.Fatalf("FormatMM(2500) = %q, want %q", got, "2.500")
	}
	if got := FormatMicro(-1_200_000); got != "-1.200000" {
		t.Fatalf("FormatMicro(-1200000) = %q, want %q", got, "-1.200000")
	}
}
