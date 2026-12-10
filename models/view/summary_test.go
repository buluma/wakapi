package view

import (
	"testing"
	"time"

	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewHourlyBreakdownViewModel_MergesCloseSegmentsPerProject(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	item := func(project, entity string, offset, duration time.Duration) *HourlyBreakdownItem {
		return &HourlyBreakdownItem{
			FromTime: t0.Add(offset),
			ToTime:   t0.Add(offset + duration),
			Duration: duration,
			Entity:   entity,
			Project:  project,
		}
	}

	vm := NewHourlyBreakdownViewModel(HourlyBreakdownItems{
		// out of order on purpose; wakapi segments interleaved with another project's
		item("wakapi", "a.go", 3*time.Minute, time.Minute),
		item("wakapi", "a.go", 0, 2*time.Minute),
		item("other", "x.go", 2*time.Minute, time.Minute),
		item("wakapi", "a.go", 4*time.Minute+HourlyBreakdownMergeGap, time.Minute),   // gap of exactly the merge gap still merges
		item("wakapi", "b.go", 6*time.Minute+2*HourlyBreakdownMergeGap, time.Minute), // gap above it starts a new segment
	})

	byProject := map[string]*HourlyBreakdownViewModel{}
	for _, p := range vm {
		byProject[p.Project] = p
	}

	require.Len(t, byProject["wakapi"].Items, 2)
	merged := byProject["wakapi"].Items[0]
	assert.Equal(t, t0, merged.FromTime)
	assert.Equal(t, t0.Add(5*time.Minute+HourlyBreakdownMergeGap), merged.ToTime)
	assert.Equal(t, 4*time.Minute, merged.Duration, "duration stays the time actually coded, not the bridged span")
	assert.Equal(t, "a.go", merged.Entity)
	assert.Equal(t, "b.go", byProject["wakapi"].Items[1].Entity)

	require.Len(t, byProject["other"].Items, 1)
	assert.Equal(t, 3, vm.NumItems())
}

func TestNewHourlyBreakdownViewModel_MergedEntitiesDropEntity(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	vm := NewHourlyBreakdownViewModel(HourlyBreakdownItems{
		{FromTime: t0, ToTime: t0.Add(time.Minute), Duration: time.Minute, Entity: "a.go", Project: "wakapi"},
		{FromTime: t0.Add(time.Minute), ToTime: t0.Add(2 * time.Minute), Duration: time.Minute, Entity: "b.go", Project: "wakapi"},
	})

	require.Len(t, vm, 1)
	require.Len(t, vm[0].Items, 1)
	assert.Empty(t, vm[0].Items[0].Entity, "a merged segment spanning several files names none of them")
}

func TestNewHourlyBreakdownItems_SetsEndTime(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	items := NewHourlyBreakdownItems(models.Durations{
		{Time: models.CustomTime(t0), Duration: 90 * time.Second, Project: "wakapi", Entity: "a.go"},
	}, func(_ uint8, k string) string { return k })

	require.Len(t, items, 1)
	assert.Equal(t, t0.Add(90*time.Second), items[0].ToTime)
}

func TestSummaryViewModelFirstDataDate(t *testing.T) {
	nairobi, err := time.LoadLocation("Africa/Nairobi")
	require.NoError(t, err)
	vm := SummaryViewModel{SummaryParams: &models.SummaryParams{From: time.Unix(0, 0).In(nairobi)}}
	assert.Empty(t, vm.FirstDataDate(), "no data, no start date")

	vm.UserFirstData = time.Date(2025, 3, 4, 22, 30, 0, 0, time.UTC)
	assert.Equal(t, "2025-03-05", vm.FirstDataDate(), "the first day is taken in the summary's time zone")
}
