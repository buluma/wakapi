package routes

import (
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/muety/wakapi/models/view"
)

type reportWindow struct {
	Start, End time.Time // End is exclusive.
}

// calendarReportLinks carries the chosen range of window to the other reports. With no selection, the links
// carry no dates, so each page keeps its own default range and the Dashboard its saved interval. The Dashboard
// always gets dates, never an interval, because the summary page saves any interval param as that default.
func calendarReportLinks(window reportWindow, selection, project string) view.ReportLinks {
	dashboard, calendar := make(url.Values), make(url.Values)
	if selection != "" && window.Start.Before(window.End) {
		dashboard.Set("from", window.Start.Format(time.DateOnly))
		dashboard.Set("to", window.End.Format(time.DateOnly))
		if selection == "all" {
			calendar.Set("range", "all")
		} else {
			calendar.Set("range", "custom")
			calendar.Set("start", window.Start.Format(time.DateOnly))
			calendar.Set("end", window.End.Add(-time.Nanosecond).Format(time.DateOnly))
		}
	}
	insights := reportLink("insights", calendar)
	if project != "" && project != "-" {
		calendar.Set("project", project)
		dashboard.Set("project", project)
	}
	return view.ReportLinks{
		Dashboard: reportLink("summary", dashboard),
		AI:        reportLink("ai", calendar),
		Insights:  insights,
	}
}

func reportLink(path string, q url.Values) string {
	if len(q) == 0 {
		return path
	}
	return path + "?" + q.Encode()
}

func insightsMidnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func insightsYearStart(year int, tz *time.Location) time.Time {
	return time.Date(year, time.January, 1, 0, 0, 0, 0, tz)
}

func monthsBefore(day time.Time, months int) time.Time {
	month := time.Date(day.Year(), day.Month()-time.Month(months), 1, 0, 0, 0, 0, day.Location())
	lastDay := month.AddDate(0, 1, -1).Day()
	return month.AddDate(0, 0, min(day.Day(), lastDay)-1)
}

func insightsMinDate(today, first time.Time) time.Time {
	year := today.Year() - 1
	if !first.IsZero() {
		year = min(year, first.In(today.Location()).Year())
	}
	return insightsYearStart(year, today.Location())
}

func resolveReportRange(q url.Values, now, first time.Time, weekStart time.Weekday) (reportWindow, error) {
	today := insightsMidnight(now)
	tomorrow := today.AddDate(0, 0, 1)
	yearStart := insightsYearStart(today.Year(), today.Location())
	window := reportWindow{Start: today, End: tomorrow}

	switch selected := q.Get("range"); selected {
	case "today":
	case "yesterday":
		window = reportWindow{today.AddDate(0, 0, -1), today}
	case "week":
		offset := (int(today.Weekday()) - int(weekStart) + 7) % 7
		window.Start = today.AddDate(0, 0, -offset)
	case "month":
		window.Start = time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location())
	case "last_6_months":
		window.Start = monthsBefore(today, 6)
	case "last_12_months":
		window.Start = monthsBefore(today, 12)
	case "", "7":
		window.Start = today.AddDate(0, 0, -6)
	case "30":
		window.Start = today.AddDate(0, 0, -29)
	case "90":
		window.Start = today.AddDate(0, 0, -89)
	case "ytd":
		window.Start = yearStart
	case "last-year":
		window = reportWindow{yearStart.AddDate(-1, 0, 0), yearStart}
	case "all":
		if !first.IsZero() && first.Before(tomorrow) {
			window.Start = insightsMidnight(first.In(today.Location()))
		}
	case "custom":
		start, startErr := time.ParseInLocation(time.DateOnly, q.Get("start"), today.Location())
		end, endErr := time.ParseInLocation(time.DateOnly, q.Get("end"), today.Location())
		if startErr != nil || endErr != nil || start.After(end) || end.After(today) || start.Before(insightsMinDate(today, first)) {
			return reportWindow{}, fmt.Errorf("choose an inclusive date range within the dates shown")
		}
		window = reportWindow{start, end.AddDate(0, 0, 1)}
	default:
		year, err := strconv.Atoi(selected)
		if err != nil || strconv.Itoa(year) != selected || first.IsZero() || year < first.In(today.Location()).Year() || year > today.Year() {
			return reportWindow{}, fmt.Errorf("choose an available date range")
		}
		window.Start = insightsYearStart(year, today.Location())
		window.End = tomorrow
		if year < today.Year() {
			window.End = window.Start.AddDate(1, 0, 0)
		}
	}
	return window, nil
}

// reportDatePicker keeps existing range URLs valid and supplies the extra calendar-year choices.
func reportDatePicker(q url.Values, defaultRange string, now, first time.Time, weekStart time.Weekday) (view.ReportDatePicker, reportWindow, error) {
	if q.Get("range") == "" {
		q.Set("range", defaultRange)
	}
	window, err := resolveReportRange(q, now, first, weekStart)
	if err != nil {
		q.Set("range", defaultRange)
		window, _ = resolveReportRange(url.Values{"range": {defaultRange}}, now, first, weekStart)
	}
	picker := view.ReportDatePicker{
		ReportRange: q.Get("range"),
		FromDate:    window.Start.Format(time.DateOnly),
		ToDate:      window.End.AddDate(0, 0, -1).Format(time.DateOnly),
		Today:       now.Format(time.DateOnly),
		MinDate:     insightsMinDate(now, first).Format(time.DateOnly),
		ExtraRanges: []view.ReportRangeOption{
			{Value: "90", Label: "Past 90 Days"},
			{Value: "last-year", Label: "Previous Calendar Year"},
		},
	}
	if !first.IsZero() {
		for year := now.Year(); year >= first.In(now.Location()).Year(); year-- {
			label := strconv.Itoa(year)
			picker.ExtraRanges = append(picker.ExtraRanges, view.ReportRangeOption{Value: label, Label: label})
		}
	}
	return picker, window, err
}
