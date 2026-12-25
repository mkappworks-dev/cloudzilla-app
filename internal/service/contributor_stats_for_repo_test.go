package service_test

import (
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestWeekWindowStart_IsTheMondayOfTheOldestWeek(t *testing.T) {
	tue := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	if got, want := service.WeekWindowStart(tue, 5), time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("WeekWindowStart = %v; want %v", got, want)
	}
}
