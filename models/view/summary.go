package view

import (
	"strings"
	"time"

	"github.com/duke-git/lancet/v2/slice"
	conf "github.com/muety/wakapi/config"
	"github.com/muety/wakapi/models"
)

type SummaryViewModel struct {
	SharedLoggedInViewModel
	*models.Summary
	*models.SummaryParams
	AvailableFilters    AvailableFilters
	AICodingStats       *models.AICodingStats
	AvatarURL           string
	EditorColors        map[string]string
	LanguageColors      map[string]string
	OSColors            map[string]string
	Timeline            []*TimelineViewModel
	HourlyBreakdown     []*HourlyBreakdownViewModel
	HourlyBreakdownFrom time.Time
	// HourlyBreakdownTooMany is set when the chart was left empty because it had too many segments to draw
	HourlyBreakdownTooMany bool
	RawQuery               string
	UserFirstData          time.Time
	DataRetentionMonths    int
}

type AvailableFilters struct {
	ProjectNames  []string
	LanguageNames []string
	MachineNames  []string
	LabelNames    []string
	CategoryNames []string
}

type TimelineViewModel struct {
	Date     time.Time       `json:"date"`
	Projects []*TimelineItem `json:"projects"`
}

type TimelineItem struct {
	Name     string        `json:"name"`
	Duration time.Duration `json:"duration"`
}

// NoLanguageLabel is shown instead of the "unknown" language. Time without a language is mostly foreground apps and browsing,
// which have no file to detect a language from, rather than files whose language could not be detected.
// The underlying key stays "unknown", which the leaderboard and the WakaTime-compatible API rely on.
const NoLanguageLabel = "No language (apps & browsing)"

// LanguageLabel returns the display name of a language summary key.
func LanguageLabel(key string) string {
	if strings.EqualFold(key, models.UnknownSummaryKey) {
		return NoLanguageLabel
	}
	return key
}

// HourlyBreakdownMergeGap is the largest gap between two of a project's segments that the hourly breakdown draws as one bar.
// Parallel sessions in other projects split a project's durations into many short ones that barely ever touch,
// and drawing each one separately quickly exceeds what the chart can render (see https://github.com/muety/wakapi/issues/871).
const HourlyBreakdownMergeGap = 5 * time.Minute

type HourlyBreakdownsViewModel []*HourlyBreakdownViewModel

type HourlyBreakdownViewModel struct {
	Items   []*HourlyBreakdownItem `json:"items"`
	Project string                 `json:"project"`
}

type HourlyBreakdownItems []*HourlyBreakdownItem

type HourlyBreakdownItem struct {
	FromTime time.Time     `json:"from_time"`
	ToTime   time.Time     `json:"to_time"`
	Duration time.Duration `json:"duration"` // time actually coded, which is less than ToTime - FromTime for merged segments
	Entity   string        `json:"entity"`
	Project  string        `json:"-"`
}

func NewTimelineViewModel(summaries []*models.Summary) []*TimelineViewModel {
	vm := make([]*TimelineViewModel, 0)
	for _, summary := range summaries {
		vm = append(vm, &TimelineViewModel{
			Date: summary.FromTime.T(),
			Projects: slice.Map(summary.Projects, func(_ int, curProject *models.SummaryItem) *TimelineItem {
				return &TimelineItem{
					Name:     curProject.Key,
					Duration: curProject.Total,
				}
			}),
		})
	}
	return vm
}

func NewHourlyBreakdownItems(durations models.Durations, resolve models.AliasResolver) HourlyBreakdownItems {
	hourlyBreakdowns := slice.
		Map(durations, func(_ int, duration *models.Duration) *HourlyBreakdownItem {
			return &HourlyBreakdownItem{
				FromTime: duration.Time.T(),
				ToTime:   duration.TimeEnd(),
				Duration: duration.Duration,
				Entity:   duration.Entity,
				Project:  duration.Project,
			}
		})

	hourlyBreakdowns = slice.Map(hourlyBreakdowns, func(_ int, item *HourlyBreakdownItem) *HourlyBreakdownItem {
		item.Project = resolve(models.SummaryProject, item.Project)
		item.Entity = resolve(models.SummaryEntity, item.Entity)
		return item
	})

	return hourlyBreakdowns
}

func NewHourlyBreakdownViewModel(items HourlyBreakdownItems) HourlyBreakdownsViewModel {
	hourlyBreakdownMap := slice.GroupWith(items, func(item *HourlyBreakdownItem) string { return item.Project })

	hourlyBreakdown := make([]*HourlyBreakdownViewModel, 0)
	for project, items := range hourlyBreakdownMap {
		hourlyBreakdown = append(hourlyBreakdown, &HourlyBreakdownViewModel{
			Items:   items,
			Project: project,
		})
	}

	hourlyBreakdownSorted := slice.Map(hourlyBreakdown, func(_ int, item *HourlyBreakdownViewModel) *HourlyBreakdownViewModel {
		slice.SortBy(item.Items, func(i, j *HourlyBreakdownItem) bool {
			return i.FromTime.Before(j.FromTime)
		})
		item.Items = mergeHourlyBreakdownItems(item.Items)
		return item
	})

	return hourlyBreakdownSorted
}

// NumItems returns the number of segments the chart would draw.
func (vm HourlyBreakdownsViewModel) NumItems() int {
	var n int
	for _, p := range vm {
		n += len(p.Items)
	}
	return n
}

// mergeHourlyBreakdownItems joins sorted segments of one project that are at most HourlyBreakdownMergeGap apart.
func mergeHourlyBreakdownItems(items []*HourlyBreakdownItem) []*HourlyBreakdownItem {
	merged := make([]*HourlyBreakdownItem, 0, len(items))
	for _, item := range items {
		if len(merged) > 0 {
			last := merged[len(merged)-1]
			if !item.FromTime.After(last.ToTime.Add(HourlyBreakdownMergeGap)) {
				if item.ToTime.After(last.ToTime) {
					last.ToTime = item.ToTime
				}
				last.Duration += item.Duration
				if last.Entity != item.Entity {
					last.Entity = ""
				}
				continue
			}
		}
		copied := *item
		merged = append(merged, &copied)
	}
	return merged
}

func (s SummaryViewModel) UserDataExpiring() bool {
	cfg := conf.Get()
	return cfg.Subscriptions.Enabled &&
		cfg.App.DataRetentionMonths > 0 &&
		!s.UserFirstData.IsZero() &&
		!s.SharedLoggedInViewModel.User.HasActiveSubscription() &&
		time.Now().AddDate(0, -cfg.App.DataRetentionMonths, 0).After(s.UserFirstData)
}

func (s *SummaryViewModel) WithSuccess(m string) *SummaryViewModel {
	s.SetSuccess(m)
	return s
}

func (s *SummaryViewModel) WithError(m string) *SummaryViewModel {
	s.SetError(m)
	return s
}
