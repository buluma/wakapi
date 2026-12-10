package view

import (
	"net/url"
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
	// Project details only: the project's rollup, as on the projects page, and its labelled entities.
	ProjectRollup            *models.ProjectRollup
	ProjectRollupUnavailable bool
	EntityBubbles            []EntityBubble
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

// ClearBranchLink links to the summary without its branch filter, keeping all other parameters.
func (s SummaryViewModel) ClearBranchLink() string {
	q, _ := url.ParseQuery(s.RawQuery)
	q.Del("branch")
	q.Del("branches")
	return "summary?" + q.Encode()
}

func (s SummaryViewModel) BackToProjectsLink() string {
	q, _ := url.ParseQuery(s.RawQuery)
	listParams, _ := url.ParseQuery(q.Get("projects_query"))
	projectQuery := make(url.Values)
	for _, key := range []string{"range", "start", "end", "q", "sort", "view", "page", "page_size"} {
		if value := listParams.Get(key); value != "" {
			projectQuery.Set(key, value)
		}
	}
	if len(projectQuery) == 0 {
		return "projects"
	}
	return "projects?" + projectQuery.Encode()
}

func (s SummaryViewModel) TopProjectLink(project string) string {
	q, _ := url.ParseQuery(s.RawQuery)
	q.Set("project", project)
	return "summary?" + q.Encode()
}

// FirstDataDate is the user's first recorded day in the summary's time zone, or "" without data. The time
// picker shows it as the start of All Time, whose From is the Unix epoch.
func (s SummaryViewModel) FirstDataDate() string {
	if s.UserFirstData.IsZero() {
		return ""
	}
	first := s.UserFirstData
	if s.SummaryParams != nil {
		first = first.In(s.SummaryParams.From.Location())
	}
	return first.Format(time.DateOnly)
}

func (s SummaryViewModel) HasCodingTime() bool {
	return s.TotalTimeByKey(models.SummaryCategory, "ai coding")+s.TotalTimeByKey(models.SummaryCategory, "coding") > 0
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
