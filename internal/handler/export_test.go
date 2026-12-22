package handler

import "testing"

func UseExpandAllBudget(t testing.TB, n int) {
	prev := expandAllBudget
	expandAllBudget = n
	t.Cleanup(func() { expandAllBudget = prev })
}

var SafeNextPath = safeNextPath

const MaxRawBlobBytes = maxRawBlobBytes
