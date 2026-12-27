package tools

import "testing"

// TestHumanBytes pins the unit boundaries used by truncation notes.
func TestHumanBytes(t *testing.T) {
	cases := map[int]string{
		0:         "0 bytes",
		512:       "512 bytes",
		1024:      "1.0 KiB",
		12_000:    "11.7 KiB",
		1 << 20:   "1.0 MiB",
		3_355_443: "3.2 MiB",
		1 << 30:   "1.0 GiB",
	}
	for n, want := range cases {
		if got := HumanBytes(n); got != want {
			t.Errorf("HumanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}
