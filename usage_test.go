package toroid

import "testing"

func TestUsageTotalTokens(t *testing.T) {
	u := Usage{Input: 100, Output: 40, Reasoning: 10, CacheRead: 500, CacheWrite: 200}
	if got, want := u.TotalTokens(), int64(150); got != want {
		t.Fatalf("TotalTokens() = %d, want %d", got, want)
	}
	if zero := (Usage{}).TotalTokens(); zero != 0 {
		t.Fatalf("zero Usage TotalTokens() = %d, want 0", zero)
	}
}
