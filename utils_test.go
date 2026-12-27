package toroid

import (
	"testing"
	"unicode/utf8"
)

func TestTruncateRunes(t *testing.T) {
	cases := []struct {
		name string
		in   string
		max  int
		want string
	}{
		{"fits", "hello", 5, "hello"},
		{"shorter max", "hello", 3, "he…"},
		{"zero max", "hello", 0, ""},
		{"negative max", "hello", -1, ""},
		{"single rune max", "hello", 1, "…"},
		{"empty", "", 3, ""},
		{"utf8 boundary", "héllo", 3, "hé…"},
		{"utf8 emoji", "a😀b😀c", 4, "a😀b…"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := TruncateRunes(tc.in, tc.max)
			if got != tc.want {
				t.Fatalf("TruncateRunes(%q, %d) = %q, want %q", tc.in, tc.max, got, tc.want)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("TruncateRunes(%q, %d) produced invalid UTF-8: %q", tc.in, tc.max, got)
			}
		})
	}
}
