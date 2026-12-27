package toroid

import (
	"testing"
	"unicode/utf8"
)

func TestEllipsize(t *testing.T) {
	tests := []struct {
		name string
		in   string
		max  int
		want string
	}{
		{"fits unchanged", "hello", 10, "hello"},
		{"ascii cut", "hello world", 8, "hello..."},
		{"keeps total length", "hello world", 5, "he..."},
		{"no room for dots", "hello", 3, "hel"},
		{"zero", "hello", 0, ""},
		{"rune aware", "héllo wörld", 8, "héllo..."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ellipsize(tt.in, tt.max)
			if got != tt.want {
				t.Fatalf("ellipsize(%q, %d) = %q, want %q", tt.in, tt.max, got, tt.want)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("ellipsize(%q, %d) = %q is not valid UTF-8", tt.in, tt.max, got)
			}
		})
	}
}
