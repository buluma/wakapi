package view

import (
	"maps"
	"net/url"
	"strconv"

	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/utils"
)

const DefaultProjectsPageSize = 24

type ProjectsViewModel struct {
	SharedLoggedInViewModel
	Projects               []*models.ProjectStats
	PageParams             *utils.PageParams
	Query                  string
	Sort                   string
	Compact                bool
	TotalProjects          int
	HasNext                bool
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

func (s *ProjectsViewModel) WithSuccess(m string) *ProjectsViewModel {
	s.SetSuccess(m)
	return s
}

func (s *ProjectsViewModel) WithError(m string) *ProjectsViewModel {
	s.SetError(m)
	return s
}

func (s *ProjectsViewModel) listQuery() url.Values {
	q := maps.Clone(s.DateQuery)
	if q == nil {
		q = make(url.Values)
	}
	if s.Sort != "" && s.Sort != "recent" {
		q.Set("sort", s.Sort)
	}
	if s.Compact {
		q.Set("view", "list")
	}
	if s.HasCustomPageSize() {
		q.Set("page_size", strconv.Itoa(s.PageParams.PageSize))
	}
	if s.Query != "" {
		q.Set("q", s.Query)
	}
	return q
}

func (s *ProjectsViewModel) HasCustomPageSize() bool {
	return s.PageParams.PageSize != DefaultProjectsPageSize
}

func (s *ProjectsViewModel) PageLink(page int) string {
	q := s.listQuery()
	q.Set("page", strconv.Itoa(page))
	return "projects?" + q.Encode()
}

func (s *ProjectsViewModel) ClearSearchLink() string {
	q := s.listQuery()
	q.Del("q")
	return "projects?" + q.Encode()
}

func (s *ProjectsViewModel) RangeLink(selection string) string {
	q := s.listQuery()
	q.Set("range", selection)
	q.Del("start")
	q.Del("end")
	return "projects?" + q.Encode()
}

func (s *ProjectsViewModel) ProjectLink(project string) string {
	q := url.Values{"project": {project}}
	listParams := s.listQuery()
	listParams.Set("page", strconv.Itoa(s.PageParams.Page))
	q.Set("projects_query", listParams.Encode())
	if s.SummaryFrom != "" {
		q.Set("from", s.SummaryFrom)
		q.Set("to", s.SummaryTo)
	} else if s.DatePicker.ReportRange == "all" {
		q.Set("interval", "any")
	}
	return "summary?" + q.Encode()
}
