//go:build race

package photon

import "testing"

// budgetAllocsLimit adds the race-runtime allocation overhead measured
// under -race (the sized-blobs budget measures 4 allocs with the race
// detector vs 2 without, from debug-string decode instrumentation).
func budgetAllocsLimit(nonRace int) int { return nonRace + 2 }

// TestBudgetAllocsLimit pins the exact race slack so a future
// "flake fix" cannot silently inflate the budgets.
func TestBudgetAllocsLimit(t *testing.T) {
	if got := budgetAllocsLimit(0); got != 2 {
		t.Fatalf("budgetAllocsLimit(0) = %d, want 2 under -race", got)
	}
	if got := budgetAllocsLimit(2); got != 4 {
		t.Fatalf("budgetAllocsLimit(2) = %d, want 4 under -race", got)
	}
}
