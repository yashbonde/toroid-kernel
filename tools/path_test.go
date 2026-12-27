package tools

import "testing"

// TestHumanBytes pins the short-size rendering used by the truncation notes:
// plain bytes below 1 KiB, then a single decimal that is dropped when zero.
func TestHumanBytes(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{0, "0 B"},
		{999, "999 B"},
		{1023, "1023 B"},
		{1024, "1 KiB"},
		{1536, "1.5 KiB"},
		{12_000, "11.7 KiB"},
		{1_048_576, "1 MiB"},
		{3_145_728, "3 MiB"},
		{1_073_741_824, "1 GiB"},
	}
	for _, c := range cases {
		if got := HumanBytes(c.n); got != c.want {
			t.Errorf("HumanBytes(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}
