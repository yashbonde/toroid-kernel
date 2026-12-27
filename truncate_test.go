package toroid

import "testing"

func TestTruncateMiddle(t *testing.T) {
	cases := []struct {
		in   string
		max  int
		want string
	}{
		{"hello", 10, "hello"},        // shorter than max: unchanged
		{"hello", 5, "hello"},         // exactly max: unchanged
		{"hello world", 5, "he…ld"},   // middle replaced, length == max
		{"ab", 1, "…"},                // max of one is just the ellipsis
		{"anything", 0, "anything"},   // non-positive max: unchanged
		{"héllo wörld", 7, "hél…rld"}, // multi-byte runes counted, not bytes
	}
	for _, c := range cases {
		if got := TruncateMiddle(c.in, c.max); got != c.want {
			t.Errorf("TruncateMiddle(%q, %d) = %q, want %q", c.in, c.max, got, c.want)
		}
	}
}
