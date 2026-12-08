package services

import (
	"time"

	"github.com/muety/wakapi/models"
)

type ProjectRollupService struct {
	heartbeatService IHeartbeatService
	summaryService   ISummaryService
	aliasService     IAliasService
	rates            *models.AIRates
}

func NewProjectRollupService(heartbeatService IHeartbeatService, summaryService ISummaryService, aliasService IAliasService) *ProjectRollupService {
	return &ProjectRollupService{
		heartbeatService: heartbeatService,
		summaryService:   summaryService,
		aliasService:     aliasService,
		rates:            models.DefaultAIRates(),
	}
}

// Get rolls up time and AI activity per aliased project for [from, to). With projects set, only those
// projects are kept; nil keeps all of them. AI activity without a project is always returned in
// Unattributed. Time without a project ("unknown") is left out, as on the summary page.
func (srv *ProjectRollupService) Get(from, to time.Time, user *models.User, projects []string) (*models.ProjectRollups, error) {
	rollups, err := srv.rollUp(from, to, user, nil)
	if err != nil {
		return nil, err
	}
	if projects != nil {
		wanted := make(map[string]*models.ProjectRollup, len(projects))
		for _, project := range projects {
			if rollup := rollups.Projects[project]; rollup != nil {
				wanted[project] = rollup
			}
		}
		rollups.Projects = wanted
	}
	return rollups, nil
}

// GetProject rolls up one aliased project for [from, to), the same way as Get, so its figures match the
// projects overview. With branches set, both time and AI activity are limited to those branches. A
// project without time or AI activity gets an empty rollup.
func (srv *ProjectRollupService) GetProject(from, to time.Time, user *models.User, project string, branches []string) (*models.ProjectRollup, error) {
	rollups, err := srv.rollUp(from, to, user, branches)
	if err != nil {
		return nil, err
	}
	if rollup := rollups.Get(project); rollup != nil {
		return rollup, nil
	}
	return &models.ProjectRollup{Project: project}, nil
}

func (srv *ProjectRollupService) rollUp(from, to time.Time, user *models.User, branches []string) (*models.ProjectRollups, error) {
	// Persisted summaries carry project time without reading heartbeats again. A branch filter needs
	// a summary computed from durations instead.
	var filters *models.Filters
	if len(branches) > 0 {
		filters = models.NewFilterWithMultiple(models.SummaryBranch, branches)
	}
	summary, err := srv.summaryService.Aliased(from, to, user, srv.summaryService.Retrieve, filters, nil, false)
	if err != nil {
		return nil, err
	}
	activity, err := srv.heartbeatService.GetProjectAIActivity(from, to, user, srv.rates.Changes(), branches)
	if err != nil {
		return nil, err
	}

	times := make(map[string]time.Duration, len(summary.Projects))
	for _, item := range summary.Projects {
		if item.Key != models.UnknownSummaryKey {
			times[item.Key] += item.TotalFixed()
		}
	}
	return models.NewProjectRollups(times, activity, func(project string) string {
		name, err := srv.aliasService.GetAliasOrDefault(user.ID, models.SummaryProject, project)
		if err != nil {
			return project
		}
		return name
	}, srv.rates), nil
}
