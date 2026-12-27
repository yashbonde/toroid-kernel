package toroid

import "testing"

func TestUsageTotal(t *testing.T) {
	u := Usage{Input: 100, Output: 40, CacheRead: 10, CacheWrite: 5, Reasoning: 7}
	if got, want := u.Total(), int64(155); got != want {
		t.Fatalf("Total() = %d, want %d", got, want)
	}
	if got := (Usage{}).Total(); got != 0 {
		t.Fatalf("zero Total() = %d, want 0", got)
	}
}
