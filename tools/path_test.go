package tools

import "testing"

func TestHumanBytes(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{0, "0B"},
		{512, "512B"},
		{1023, "1023B"},
		{1024, "1KiB"},
		{12_000, "11KiB"},
		{1 << 20, "1.0MiB"},
		{5 << 20, "5.0MiB"},
		{(5 << 20) + (1 << 19), "5.5MiB"},
	}
	for _, c := range cases {
		if got := HumanBytes(c.in); got != c.want {
			t.Errorf("HumanBytes(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}
