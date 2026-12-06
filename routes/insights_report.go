package routes

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/muety/wakapi/models"
)

type insightsDay struct {
	Date     string
	Duration time.Duration
	Level    string
}

type insightsYear struct {
	Year   int
	Offset int // Grid row of January 1.
	Months []insightsMonth
	Days   []insightsDay
}

type insightsMonth struct {
	Name   string
	Column int
}

type insightsRank struct {
	Name      string
	Duration  time.Duration
	Width     int
	HasSample bool
}

type insightsBreakdown struct {
	Name  string
	Items []insightsRank
}

type insightsModel struct {
	Name     string
	Duration time.Duration
	Lines    int64
	HasLines bool
}

type insightsReport struct {
	Total, Average, AITime, ManualTime time.Duration
	ActiveDays, AIShare                int
	AILines, HumanLines                int64
	HasAIChanges, HasHumanChanges      bool
	BestDay                            insightsDay
	Weekdays                           []insightsRank
	Years                              []insightsYear
	Breakdowns                         []insightsBreakdown
	Models                             []insightsModel
	daily                              map[string]time.Duration
	byModel                            map[string]insightsModel
}

func (r insightsReport) HasCodingTime() bool {
	return r.AITime+r.ManualTime > 0
}

func insightsWidth(value, maxValue time.Duration) int {
	if value <= 0 || maxValue <= 0 {
		return 0
	}
	return max(1, int(100*float64(value)/float64(maxValue)))
}

func (r *insightsReport) addDurations(durations models.Durations, tz *time.Location, alias func(uint8, string) string) {
	r.daily = make(map[string]time.Duration)
	r.byModel = make(map[string]insightsModel)
	dimensions := []struct {
		name string
		kind uint8
	}{
		{"Projects", models.SummaryProject},
		{"Languages", models.SummaryLanguage},
		{"Operating systems", models.SummaryOS},
	}
	totals := make([]map[string]time.Duration, len(dimensions))
	for i := range totals {
		totals[i] = make(map[string]time.Duration)
	}
	for _, d := range durations {
		if d.Duration <= 0 {
			continue
		}
		r.daily[d.Time.T().In(tz).Format(time.DateOnly)] += d.Duration
		switch d.Category {
		case "coding":
			r.ManualTime += d.Duration
		case "ai coding":
			r.AITime += d.Duration
			name := strings.TrimSpace(d.AIModel)
			model := r.byModel[name]
			model.Duration += d.Duration
			r.byModel[name] = model
		}
		for i, dimension := range dimensions {
			totals[i][d.GetKey(dimension.kind)] += d.Duration
		}
	}
	if r.HasCodingTime() {
		r.AIShare = int(100*float64(r.AITime)/float64(r.AITime+r.ManualTime) + 0.5)
	}
	for i, dimension := range dimensions {
		aliased := make(map[string]time.Duration)
		for name, duration := range totals[i] {
			aliased[alias(dimension.kind, name)] += duration
		}
		items := make([]insightsRank, 0, len(aliased))
		for name, duration := range aliased {
			items = append(items, insightsRank{Name: name, Duration: duration, HasSample: true})
		}
		slices.SortFunc(items, func(a, b insightsRank) int {
			if a.Duration != b.Duration {
				if a.Duration > b.Duration {
					return -1
				}
				return 1
			}
			return strings.Compare(a.Name, b.Name)
		})
		items = items[:min(5, len(items))]
		for j := range items {
			items[j].Width = insightsWidth(items[j].Duration, items[0].Duration)
		}
		r.Breakdowns = append(r.Breakdowns, insightsBreakdown{Name: dimension.name, Items: items})
	}
}

func (r *insightsReport) addLineChanges(changes models.AILineChangesByModel) {
	r.AILines += changes.AILineChanges
	r.HumanLines += changes.HumanLineChanges
	r.HasHumanChanges = r.HasHumanChanges || changes.HumanReports > 0
	if changes.AIReports > 0 {
		r.HasAIChanges = true
		model := r.byModel[changes.AIModel]
		model.Lines += changes.AILineChanges
		model.HasLines = true
		r.byModel[changes.AIModel] = model
	}
}

func (r *insightsReport) buildCalendar(start, end time.Time) {
	var weekdayTotals [7]time.Duration
	var weekdayCounts [7]int
	for day := start; day.Before(end); day = day.AddDate(0, 0, 1) {
		date := day.Format(time.DateOnly)
		duration := r.daily[date]
		r.Total += duration
		weekdayTotals[day.Weekday()] += duration
		weekdayCounts[day.Weekday()]++
		if duration > 0 {
			r.ActiveDays++
		}
		if duration > r.BestDay.Duration {
			r.BestDay = insightsDay{Date: date, Duration: duration}
		}
	}

	var dayCount int
	var maxWeekday time.Duration
	for i := range 7 {
		weekday := time.Weekday((i + 1) % 7)
		average := time.Duration(0)
		count := weekdayCounts[weekday]
		if count > 0 {
			average = weekdayTotals[weekday] / time.Duration(count)
		}
		dayCount += count
		maxWeekday = max(maxWeekday, average)
		r.Weekdays = append(r.Weekdays, insightsRank{Name: weekday.String(), Duration: average, HasSample: count > 0})
	}
	if dayCount > 0 {
		r.Average = r.Total / time.Duration(dayCount)
	}
	for i := range r.Weekdays {
		r.Weekdays[i].Width = insightsWidth(r.Weekdays[i].Duration, maxWeekday)
	}
	for year := end.AddDate(0, 0, -1).Year(); year >= start.Year(); year-- {
		jan := insightsYearStart(year, start.Location())
		calendar := insightsYear{Year: year, Offset: (int(jan.Weekday())+6)%7 + 1}
		for date := jan; date.Year() == year; date = date.AddDate(0, 0, 1) {
			if date.Day() == 1 {
				calendar.Months = append(calendar.Months, insightsMonth{
					Name: date.Format("Jan"), Column: (date.YearDay()+calendar.Offset-2)/7 + 1,
				})
			}
			day := insightsDay{Date: date.Format(time.DateOnly), Level: "outside"}
			if !date.Before(start) && date.Before(end) {
				day.Duration = r.daily[day.Date]
				day.Level = "0"
				if day.Duration > 0 {
					day.Level = strconv.Itoa((insightsWidth(day.Duration, r.BestDay.Duration) + 24) / 25)
				}
			}
			calendar.Days = append(calendar.Days, day)
		}
		r.Years = append(r.Years, calendar)
	}
	for name, model := range r.byModel {
		model.Name = name
		r.Models = append(r.Models, model)
	}
	slices.SortFunc(r.Models, func(a, b insightsModel) int {
		if a.Duration > b.Duration {
			return -1
		}
		if a.Duration < b.Duration {
			return 1
		}
		if a.Lines > b.Lines {
			return -1
		}
		if a.Lines < b.Lines {
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
}
