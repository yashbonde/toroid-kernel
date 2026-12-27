package toroid

import "testing"

func TestUsageTotal(t *testing.T) {
	u := Usage{Input: 10, Output: 20, Reasoning: 5, CacheRead: 3, CacheWrite: 2}
	if got := u.Total(); got != 40 {
		t.Fatalf("Total() = %d, want 40", got)
	}
	if got := (Usage{}).Total(); got != 0 {
		t.Fatalf("zero Total() = %d, want 0", got)
	}
}
