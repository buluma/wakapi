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
	require.Len(t, report.Years, 2)
	require.Equal(t, "outside", report.Years[0].Days[7].Level)
	require.Equal(t, "0", report.Years[0].Days[0].Level)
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
	require.Equal(t, "0", report.Years[0].Days[0].Level)
}
