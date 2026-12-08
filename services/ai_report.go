package services

import (
	"cmp"
	"context"
	"iter"
	"slices"
	"time"

	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/models"
)

type AIReportService struct {
	heartbeatService IHeartbeatService
	durationService  IDurationService
	aliasService     IAliasService
}

func NewAIReportService(heartbeatService IHeartbeatService, durationService IDurationService, aliasService IAliasService) *AIReportService {
	return &AIReportService{
		heartbeatService: heartbeatService,
		durationService:  durationService,
		aliasService:     aliasService,
	}
}

// Get assembles the AI report and recorded code review stats for [from, to). With project set, only
// heartbeats whose project aliases to it are counted, as in the project rollup. It returns the
// first heartbeat read error instead of a partial report. Failing to load review time is not an
// error: the stats are returned with TimeUnavailable set.
func (srv *AIReportService) Get(ctx context.Context, from, to time.Time, user *models.User, project string) (models.AIReport, models.CodeReviewStats, error) {
	alias := func(project string) string {
		name, err := srv.aliasService.GetAliasOrDefault(user.ID, models.SummaryProject, project)
		if err != nil {
			return project
		}
		return name
	}
	heartbeats := srv.heartbeatService.StreamAIActivity(ctx, from, to, user)
	if project != "" {
		heartbeats = onlyProject(heartbeats, project, alias)
	}
	report, err := models.NewAIReport(from, to, heartbeats)
	if err != nil {
		return models.AIReport{}, models.CodeReviewStats{}, err
	}
	if len(report.ReviewHeartbeats) == 0 {
		return report, models.CodeReviewStats{}, nil
	}

	// Reuse cached review durations. The duration service generates any
	// missing tail before applying the category filter.
	durations, err := srv.durationService.Get(ctx, from, to, user,
		models.NewFiltersWith(models.SummaryCategory, models.HeartbeatCategoryCodeReviewing), nil, false)
	if err != nil {
		config.Log().Error("failed to load code review durations", "user", user.ID, "error", err)
	}
	// Review time only counts for projects with review heartbeats, so other projects' durations drop out.
	reviews := summarizeCodeReviews(report.ReviewHeartbeats, durations, alias)
	reviews.TimeUnavailable = err != nil
	return report, reviews, nil
}

// onlyProject keeps the heartbeats whose stored project aliases to project. Heartbeats without a
// project never match.
func onlyProject(heartbeats iter.Seq2[*models.Heartbeat, error], project string, alias func(string) string) iter.Seq2[*models.Heartbeat, error] {
	return func(yield func(*models.Heartbeat, error) bool) {
		aliased := make(map[string]string)
		for hb, err := range heartbeats {
			if err == nil {
				if hb.Project == "" || hb.IsPlaceholderProject() {
					continue
				}
				name, ok := aliased[hb.Project]
				if !ok {
					name = alias(hb.Project)
					aliased[hb.Project] = name
				}
				if name != project {
					continue
				}
			}
			if !yield(hb, err) {
				return
			}
		}
	}
}

func summarizeCodeReviews(counts map[string]int64, durations models.Durations, alias func(string) string) models.CodeReviewStats {
	var stats models.CodeReviewStats
	projects := make(map[string]models.CodeReviewProject, len(counts))
	projectNames := make(map[string]string, len(counts))
	for project, count := range counts {
		name := project
		if project != "" {
			name = alias(project)
		}
		projectNames[project] = name
		row := projects[name]
		row.Name = name
		row.Heartbeats += count
		projects[name] = row
		stats.Heartbeats += count
	}

	for _, duration := range durations {
		name, recorded := projectNames[duration.Project]
		if !recorded || duration.Duration <= 0 || duration.Category != models.HeartbeatCategoryCodeReviewing {
			continue
		}
		row := projects[name]
		row.Duration += duration.Duration
		projects[name] = row
		stats.Duration += duration.Duration
	}
	for _, project := range projects {
		stats.Projects = append(stats.Projects, project)
	}
	slices.SortFunc(stats.Projects, func(a, b models.CodeReviewProject) int {
		return cmp.Or(cmp.Compare(b.Duration, a.Duration), cmp.Compare(b.Heartbeats, a.Heartbeats), cmp.Compare(a.Name, b.Name))
	})
	return stats
}
