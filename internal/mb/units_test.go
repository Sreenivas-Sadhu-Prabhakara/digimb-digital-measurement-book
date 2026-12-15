package mb

import (
	"strings"
	"testing"
)

func TestParseDimensionsAgainstTheUnit(t *testing.T) {
	cases := []struct {
		name         string
		unit         Unit
		nos, l, b, d string
		want         Dimensions
		errIs        string
	}{
		{
			name: "a volume needs all three",
			unit: UnitCum, nos: "4", l: "1.500", b: "1.500", d: "0.300",
			want: Dimensions{4, 1500, 1500, 300},
		},
		{
			name: "an area item with D left out is right",
			unit: UnitSqm, nos: "1", l: "10.000", b: "1.200", d: "",
			want: Dimensions{Nos: 1, LMM: 10000, BMM: 1200},
		},
		{
			name: "an area item with D given is refused, not ignored",
			unit: UnitSqm, nos: "1", l: "10.000", b: "1.200", d: "0.100",
			errIs: "leave it blank",
		},
		{
			name: "a volume item with D left out is refused",
			unit: UnitCum, nos: "1", l: "10.000", b: "1.200", d: "",
			errIs: "depth or height (D) is required",
		},
		{
			name: "a length item takes L alone",
			unit: UnitRm, nos: "2", l: "6.250",
			want: Dimensions{Nos: 2, LMM: 6250},
		},
		{
			name: "a length item with B given is refused",
			unit: UnitRm, nos: "2", l: "6.250", b: "0.200",
			errIs: "breadth (B) was given",
		},
		{
			name: "a count takes no dimensions",
			unit: UnitNos, nos: "17",
			want: Dimensions{Nos: 17},
		},
		{
			name: "a count with a length given is refused",
			unit: UnitNos, nos: "17", l: "1.000",
			errIs: "length (L) was given",
		},
		{
			name: "a zero depth is refused",
			unit: UnitCum, nos: "1", l: "10.000", b: "1.200", d: "0",
			errIs: "is zero",
		},
		{
			name: "a zero length is refused",
			unit: UnitSqm, nos: "1", l: "0.000", b: "1.200",
			errIs: "is zero",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseDimensions(tc.unit, tc.nos, tc.l, tc.b, tc.d)
			if tc.errIs != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errIs) {
					t.Fatalf("ParseDimensions = %+v, %v; want an error about %q", got, err, tc.errIs)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseDimensions: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ParseDimensions = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseUnit(t *testing.T) {
	for _, raw := range []string{"cum", "CUM", " sqm ", "rm", "nos"} {
		if _, err := ParseUnit(raw); err != nil {
			t.Fatalf("ParseUnit(%q): %v", raw, err)
		}
	}
	for _, raw := range []string{"", "m3", "kg", "quintal", "litre"} {
		if got, err := ParseUnit(raw); err == nil {
			t.Fatalf("ParseUnit(%q) = %q, want a refusal", raw, got)
		}
	}
}

func TestLineReadsLikeAPage(t *testing.T) {
	cases := []struct {
		unit Unit
		dims Dimensions
		want string
	}{
		{UnitCum, Dimensions{4, 1500, 1500, 300}, "4 × 1.500 × 1.500 × 0.300"},
		{UnitSqm, Dimensions{Nos: 1, LMM: 10000, BMM: 1200}, "1 × 10.000 × 1.200"},
		{UnitRm, Dimensions{Nos: 2, LMM: 6250}, "2 × 6.250"},
		{UnitNos, Dimensions{Nos: 17}, "17"},
	}
	for _, tc := range cases {
		t.Run(string(tc.unit), func(t *testing.T) {
			if got := tc.dims.Line(tc.unit); got != tc.want {
				t.Fatalf("Line = %q, want %q", got, tc.want)
			}
		})
	}
}
