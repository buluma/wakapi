package view

import (
	"maps"
	"net/url"
	"strconv"

	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/utils"
)

type ProjectsViewModel struct {
	SharedLoggedInViewModel
	Projects               []*models.ProjectStats
	PageParams             *utils.PageParams
	Query                  string
	DatePicker             ReportDatePicker
	DateQuery              url.Values
	SummaryFrom, SummaryTo string
	Rollups                *models.ProjectRollups
	RollupUnavailable      bool
}

// Rollup returns the time and AI rollup of a project on this page, which is empty for a project
// without time or AI activity, or nil when no rollup was loaded.
func (s *ProjectsViewModel) Rollup(project string) *models.ProjectRollup {
	if s.Rollups == nil {
		return nil
	}
	if rollup := s.Rollups.Get(project); rollup != nil {
		return rollup
	}
	return &models.ProjectRollup{Project: project}
}

func (s *ProjectsViewModel) LangIcon(lang string) string {
	return GetLanguageIcon(lang)
}

func (s *ProjectsViewModel) MaxHeartbeatCount() int64 {
	highest := int64(1)
	for _, project := range s.Projects {
		highest = max(highest, project.Count)
	}
	return highest
}

func (s *ProjectsViewModel) WithSuccess(m string) *ProjectsViewModel {
	s.SetSuccess(m)
	return s
}

func (s *ProjectsViewModel) WithError(m string) *ProjectsViewModel {
	s.SetError(m)
	return s
}

func (s *ProjectsViewModel) PageLink(page int) string {
	q := maps.Clone(s.DateQuery)
	if q == nil {
		q = make(url.Values)
	}
	q.Set("page", strconv.Itoa(page))
	if s.Query != "" {
		q.Set("q", s.Query)
	}
	return "projects?" + q.Encode()
}

func (s *ProjectsViewModel) ClearSearchLink() string {
	if len(s.DateQuery) == 0 {
		return "projects"
	}
	return "projects?" + s.DateQuery.Encode()
}

func (s *ProjectsViewModel) ProjectLink(project string) string {
	q := url.Values{"project": {project}}
	if s.SummaryFrom != "" {
		q.Set("from", s.SummaryFrom)
		q.Set("to", s.SummaryTo)
	}
	return "summary?" + q.Encode()
}
