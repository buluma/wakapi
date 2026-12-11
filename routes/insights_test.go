package routes

import (
	"net/url"
	"testing"
	"time"

	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/require"
)

func TestInsightsRange(t *testing.T) {
	tz, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	now := time.Date(2024, 3, 11, 2, 0, 0, 0, time.UTC)
	first := time.Date(2020, 1, 1, 2, 0, 0, 0, time.UTC)

	for _, tc := range []struct{ query, start, through string }{
		{"range=today", "2024-03-10", "2024-03-10"},
		{"range=yesterday", "2024-03-09", "2024-03-09"},
		{"range=week", "2024-03-04", "2024-03-10"},
		{"range=month", "2024-03-01", "2024-03-10"},
		{"range=last_6_months", "2023-09-10", "2024-03-10"},
		{"range=last_12_months", "2023-03-10", "2024-03-10"},
		{"", "2024-03-04", "2024-03-10"},
		{"range=30", "2024-02-10", "2024-03-10"},
		{"range=90", "2023-12-12", "2024-03-10"},
		{"range=ytd", "2024-01-01", "2024-03-10"},
		{"range=last-year", "2023-01-01", "2023-12-31"},
		{"range=2020", "2020-01-01", "2020-12-31"},
		{"range=2024", "2024-01-01", "2024-03-10"},
		{"range=all", "2019-12-31", "2024-03-10"},
		{"range=custom&start=2024-02-29&end=2024-03-10", "2024-02-29", "2024-03-10"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			q, err := url.ParseQuery(tc.query)
			require.NoError(t, err)
			window, err := resolveReportRange(q, now.In(tz), first, time.Monday)
			require.NoError(t, err)
			require.Equal(t, tc.start, window.Start.Format(time.DateOnly))
			require.Equal(t, tc.through, window.End.AddDate(0, 0, -1).Format(time.DateOnly))
			require.Equal(t, tc.through == "2024-03-10", window.End.Equal(time.Date(2024, 3, 11, 0, 0, 0, 0, tz)))
			if tc.query == "range=today" {
				require.Equal(t, 23*time.Hour, window.End.Sub(window.Start))
			}
		})
	}

	for _, query := range []string{"range=2025", "range=foo", "range=2018", "range=custom", "range=custom&start=2023-02-29&end=2024-01-01", "range=custom&start=2024-03-10&end=2024-03-09", "range=custom&start=2024-03-10&end=2024-03-11"} {
		q, err := url.ParseQuery(query)
		require.NoError(t, err)
		_, err = resolveReportRange(q, now.In(tz), first, time.Monday)
		require.Error(t, err, query)
	}
}

func TestInsightsSparseActivity(t *testing.T) {
	start := time.Date(2024, 12, 30, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 8)
	report := insightsReport{}
	report.addDurations(models.Durations{
		{Time: models.CustomTime(start), Duration: 30 * time.Minute, Category: "coding", Project: "first"},
		{Time: models.CustomTime(start.AddDate(0, 0, 1)), Duration: time.Hour, Category: "ai coding", AIModel: "example", Project: "second"},
		{Time: models.CustomTime(start.AddDate(0, 0, 1)), Duration: 30 * time.Minute, Category: "reviewing", Project: "second"},
	}, time.UTC, func(_ uint8, name string) string { return name })
	report.addLineChanges(models.AILineChangesByModel{AIModel: "example", AIReports: 2})
	report.buildCalendar(start, end)

	require.Equal(t, 2*time.Hour, report.Total)
	require.Equal(t, 15*time.Minute, report.Average)
	require.Equal(t, 2, report.ActiveDays)
	require.Equal(t, "2024-12-31", report.BestDay.Date)
	require.Equal(t, 15*time.Minute, report.Weekdays[0].Duration)
	require.Equal(t, 90*time.Minute, report.Weekdays[1].Duration)
	require.Equal(t, 67, report.AIShare)
	require.True(t, report.HasAIChanges)
	require.Zero(t, report.AILines)
	require.False(t, report.HasHumanChanges)
	require.Empty(t, report.Years)
	require.Len(t, report.Days, 8)
	require.Equal(t, "2024-12-30", report.Days[0].Date)
	require.Equal(t, "2025-01-06", report.Days[7].Date)
	require.Zero(t, report.Days[7].Duration)
	require.Equal(t, 2, report.Weekdays[0].Samples)
	require.Equal(t, 1, report.Weekdays[1].Samples)
	require.Equal(t, "second", report.Breakdowns[0].Items[0].Name)
	require.True(t, report.Models[0].HasLines)
}

func TestInsightsEmptyHistory(t *testing.T) {
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	window, err := resolveReportRange(url.Values{"range": {"all"}}, now, time.Time{}, time.Monday)
	require.NoError(t, err)
	report := insightsReport{}
	report.buildCalendar(window.Start, window.End)
	require.Zero(t, report.ActiveDays)
	require.Zero(t, report.Average)
	require.False(t, report.HasCodingTime())
	require.False(t, report.HasAIChanges)
	require.Empty(t, report.Models)
	require.Empty(t, report.Years)
	require.Len(t, report.Days, 1)
	require.Zero(t, report.Days[0].Duration)
}

func TestInsightsPresentationByRange(t *testing.T) {
	start := time.Date(2024, 12, 30, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		days  int
		years int
	}{
		{1, 0},
		{7, 0},
		{31, 0},
		{32, 2},
		{90, 2},
	} {
		end := start.AddDate(0, 0, tc.days)
		report := insightsReport{daily: map[string]time.Duration{
			"2024-12-30": 4 * time.Hour,
			"2024-12-31": 24 * time.Hour,
		}}
		report.buildCalendar(start, end)
		require.Len(t, report.Years, tc.years)
		if tc.years == 0 {
			require.Len(t, report.Days, tc.days)
			require.Equal(t, 50, report.Days[0].Width)
		} else {
			require.Empty(t, report.Days)
			require.Equal(t, "2025-01-01", report.Years[0].Days[0].Date)
			require.Equal(t, end.AddDate(0, 0, -1).Format(time.DateOnly), report.Years[0].Days[len(report.Years[0].Days)-1].Date)
			require.Len(t, report.Years[1].Days, 2)
			require.Equal(t, "Dec", report.Years[1].Months[0].Name)
			require.Equal(t, "2", report.Years[1].Days[0].Level)
			require.Equal(t, "4", report.Years[1].Days[1].Level)
		}
		if tc.days == 1 {
			require.Zero(t, report.Weekdays[1].Samples)
			require.Equal(t, 50, report.Weekdays[0].Width)
		}
	}
}

func TestInsightsHeatmapLabelsBothMonthsInFirstWeek(t *testing.T) {
	start := time.Date(2026, time.August, 31, 0, 0, 0, 0, time.UTC)
	var report insightsReport
	report.buildCalendar(start, start.AddDate(0, 0, 32))

	require.Len(t, report.Years, 1)
	require.Equal(t, []insightsMonth{
		{Name: "Aug–Sep", Column: 1},
		{Name: "Oct", Column: 5},
	}, report.Years[0].Months)
}

func TestInsightsHeatmapMergesMonthLabelsInNeighbouringColumns(t *testing.T) {
	for _, tc := range []struct {
		start  time.Time
		months []insightsMonth
	}{
		// Thursday 27 Aug: Sep starts one column later, too close for two labels.
		{time.Date(2026, time.August, 27, 0, 0, 0, 0, time.UTC), []insightsMonth{
			{Name: "Aug–Sep", Column: 1}, {Name: "Oct", Column: 6},
		}},
		// Thursday 20 Aug: Sep starts two columns later, wide enough for both labels.
		{time.Date(2026, time.August, 20, 0, 0, 0, 0, time.UTC), []insightsMonth{
			{Name: "Aug", Column: 1}, {Name: "Sep", Column: 3}, {Name: "Oct", Column: 7},
		}},
	} {
		var report insightsReport
		report.buildCalendar(tc.start, time.Date(2026, time.October, 2, 0, 0, 0, 0, time.UTC))
		require.Len(t, report.Years, 1)
		require.Equal(t, tc.months, report.Years[0].Months, tc.start.Format(time.DateOnly))
	}
}

func TestInsightsHeatmapLevelsUseCodingDayBands(t *testing.T) {
	start := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	report := insightsReport{daily: map[string]time.Duration{
		"2026-01-01": 2 * time.Hour,
		"2026-01-02": 3 * time.Hour,
		"2026-01-03": 5 * time.Hour,
		"2026-01-04": 7 * time.Hour,
	}}
	report.buildCalendar(start, start.AddDate(0, 0, 40))

	var levels []string
	for _, day := range report.Years[0].Days[:5] {
		levels = append(levels, day.Level)
	}
	require.Equal(t, []string{"1", "2", "3", "4", "0"}, levels)
}
