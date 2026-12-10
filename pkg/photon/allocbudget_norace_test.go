//go:build !race

package photon

import "testing"

// budgetAllocsLimit returns the allocation limit for budget tests in
// non-race builds: the measured count itself.
func budgetAllocsLimit(nonRace int) int { return nonRace }

// TestBudgetAllocsLimit pins the exact non-race limits so a future
// "flake fix" cannot silently inflate the budgets.
func TestBudgetAllocsLimit(t *testing.T) {
	if got := budgetAllocsLimit(0); got != 0 {
		t.Fatalf("budgetAllocsLimit(0) = %d, want 0 without -race", got)
	}
	if got := budgetAllocsLimit(2); got != 2 {
		t.Fatalf("budgetAllocsLimit(2) = %d, want 2 without -race", got)
	}
}
