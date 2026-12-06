package routes

import (
	"cmp"
	"slices"
	"time"

	"github.com/muety/wakapi/models"
)

type codeReviewProject struct {
	Name       string
	Duration   time.Duration
	Heartbeats int64
}

type codeReviewStats struct {
	Duration        time.Duration
	Heartbeats      int64
	Projects        []codeReviewProject
	TimeUnavailable bool
}

func summarizeCodeReviews(counts map[string]int64, durations models.Durations, alias func(string) string) codeReviewStats {
	var stats codeReviewStats
	projects := make(map[string]codeReviewProject, len(counts))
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
	slices.SortFunc(stats.Projects, func(a, b codeReviewProject) int {
		return cmp.Or(cmp.Compare(b.Duration, a.Duration), cmp.Compare(b.Heartbeats, a.Heartbeats), cmp.Compare(a.Name, b.Name))
	})
	return stats
}
