package router

import (
	"testing"
	"time"
)

func UseRequestHighlightTime(t testing.TB, d time.Duration) {
	prev := requestHighlightTime
	requestHighlightTime = d
	t.Cleanup(func() { requestHighlightTime = prev })
}
