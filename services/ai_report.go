package services

import (
	"cmp"
	"context"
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

// Get assembles the AI report and recorded code review stats for [from, to). It returns the
// first heartbeat read error instead of a partial report. Failing to load review time is not an
// error: the stats are returned with TimeUnavailable set.
func (srv *AIReportService) Get(ctx context.Context, from, to time.Time, user *models.User) (models.AIReport, models.CodeReviewStats, error) {
	report, err := models.NewAIReport(from, to, srv.heartbeatService.StreamAIActivity(ctx, from, to, user))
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
	reviews := summarizeCodeReviews(report.ReviewHeartbeats, durations, func(project string) string {
		name, err := srv.aliasService.GetAliasOrDefault(user.ID, models.SummaryProject, project)
		if err != nil {
			return project
		}
		return name
	})
	reviews.TimeUnavailable = err != nil
	return report, reviews, nil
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
