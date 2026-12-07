package helpers

import (
	"testing"
	"time"

	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/assert"
)

func TestResolveMaximumRange_Default(t *testing.T) {
	for i := 1; i <= 367; i++ {
		err1, maximumInterval := ResolveMaximumRange(i)
		err2, from, to := ResolveIntervalTZ(maximumInterval, time.UTC, time.Monday)

		assert.Nil(t, err1)
		assert.Nil(t, err2)
		assert.LessOrEqual(t, to.Sub(from), time.Duration(i*24)*time.Hour)
	}
}

func TestResolveMaximumRange_EdgeCases(t *testing.T) {
	err, _ := ResolveMaximumRange(0)
	assert.NotNil(t, err)

	_, maximumInterval := ResolveMaximumRange(-1)
	assert.Equal(t, models.IntervalAny, maximumInterval)
}

func TestResolveYesterdayAcrossDST(t *testing.T) {
	tz, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name  string
		month time.Month
		day   int
		hours time.Duration
	}{
		{"spring forward", time.March, 29, 23},
		{"fall back", time.October, 25, 25},
	} {
		t.Run(test.name, func(t *testing.T) {
			today := time.Date(2026, test.month, test.day+1, 0, 0, 0, 0, tz)
			yesterday := time.Date(2026, test.month, test.day, 0, 0, 0, 0, tz)
			err, from, to := resolveIntervalAt(models.IntervalYesterday, today.Add(12*time.Hour), time.Monday)
			assert.NoError(t, err)
			assert.Equal(t, yesterday, from)
			assert.Equal(t, today, to)
			assert.Equal(t, test.hours*time.Hour, to.Sub(from))
		})
	}
}
