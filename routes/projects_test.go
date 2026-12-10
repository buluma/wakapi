package routes

import (
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/middlewares"
	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type projectRollupServiceStub struct {
	rollups  *models.ProjectRollups
	err      error
	from, to time.Time
	projects []string
	branches []string
}

func (s *projectRollupServiceStub) Get(from, to time.Time, _ *models.User, projects []string) (*models.ProjectRollups, error) {
	s.from, s.to, s.projects = from, to, projects
	return s.rollups, s.err
}

// GetProject returns the stub's rollup for project, as the service would from Get.
func (s *projectRollupServiceStub) GetProject(from, to time.Time, _ *models.User, project string, branches []string) (*models.ProjectRollup, error) {
	s.from, s.to, s.projects, s.branches = from, to, []string{project}, branches
	if s.err != nil {
		return nil, s.err
	}
	if rollup := s.rollups.Get(project); rollup != nil {
		return rollup, nil
	}
	return &models.ProjectRollup{Project: project}, nil
}

func TestProjectsPageShowsRollup(t *testing.T) {
	oldConfig, oldTemplates := config.Get(), templates
	t.Cleanup(func() {
		config.Set(oldConfig)
		templates = oldTemplates
	})
	config.Set(config.Empty())
	Init()

	user := &models.User{ID: "user", Location: "UTC"}
	first := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	stats := []*models.ProjectStats{
		{Project: "app", Count: 3, First: models.CustomTime(first), Last: models.CustomTime(first)},
		{Project: "quiet", Count: 1, First: models.CustomTime(first), Last: models.CustomTime(first)},
	}
	measured := models.NewProjectRollups(map[string]time.Duration{"app": 90 * time.Minute}, []models.ProjectAIActivity{
		{Project: "app", AISession: "s1", AILineChanges: 30, AILineChurn: 30, Prompts: 2, PromptChars: 100},
		{Project: "app", HumanLineChanges: 10, HumanLineChurn: 10, HumanReports: 1},
		{Project: "", AISession: "loose", AIInputTokens: 7, Prompts: 1},
		// Half the tokens have no cache split: priced, but without cache reads the estimate is partial.
		{Project: "app", AISession: "s1", AIModel: "gpt-6.2-sol", RatesAt: first, AICodingStats: models.AICodingStats{AIOutputTokens: 1_000_000}},
		{Project: "app", AISession: "s1", AIModel: "gpt-6.2-sol", RatesAt: first, AICodingStats: models.AICodingStats{AIInputTokens: 1_000_000}, UnsplitInputTokens: 1_000_000},
	}, func(project string) string { return project }, models.NewAIRates([]models.AIModelRate{
		{Model: "gpt-6.2-sol", EffectiveFromMs: first.UnixMilli(), Available: true, Prompt: 2, Completion: 10, CacheRead: 0.1, Multiplier: 1},
	}))

	for _, tc := range []struct {
		name     string
		rollup   *projectRollupServiceStub
		want     []string
		unwanted []string
	}{
		{name: "rollup", rollup: &projectRollupServiceStub{rollups: measured},
			want: []string{`class="project-card-time"`, "1 hrs 30 mins", "75%", "Prompt and token details", "No AI activity recorded", "AI activity without a project",
				"Estimated AI cost", "$12.00", "Partial: cache reads not reported", "Cost estimate details", "gpt-6.2-sol", "priced without cache reads", "Unpriced", "long-context rates are not applied",
				"Avg. prompts per session with prompts", `Est. cost per AI line change</dt>`, "Counts only lines from heartbeats that name their model."},
			unwanted: []string{"lines from heartbeats naming their model"}},
		{name: "rollup failure keeps the projects", rollup: &projectRollupServiceStub{err: errors.New("query failed")},
			want: []string{"app", "quiet", "temporarily unavailable"}, unwanted: []string{`class="project-card-time"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			heartbeatService := new(mocks.HeartbeatServiceMock)
			projectService := new(mocks.ProjectServiceMock)
			heartbeatService.On("GetRangeByUser", user).Return(&models.RangeByUser{First: models.CustomTime(first)}, nil).Once()
			projectService.On("GetUserProjectStats", user, mock.Anything, mock.Anything, "", mock.Anything, false).Return(stats, nil).Once()

			handler := NewProjectsHandler(nil, heartbeatService, projectService, tc.rollup)
			httpHandler := middlewares.NewSharedDataMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				middlewares.SetPrincipal(r, user)
				handler.GetIndex(w, r)
			}))
			response := httptest.NewRecorder()
			httpHandler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/projects?range=custom&start=2025-01-01&end=2025-01-07", nil))
			require.Equal(t, http.StatusOK, response.Code)
			body := response.Body.String()
			for _, want := range tc.want {
				require.Contains(t, body, want)
			}
			for _, unwanted := range tc.unwanted {
				require.NotContains(t, body, unwanted)
			}
			// The page rolls up the full date range once so sort order can use the same figures.
			require.Nil(t, tc.rollup.projects)
			require.Equal(t, first, tc.rollup.from)
			require.Equal(t, first.AddDate(0, 0, 7), tc.rollup.to)
		})
	}
}

func TestProjectsPageRemembersRange(t *testing.T) {
	oldConfig, oldTemplates := config.Get(), templates
	t.Cleanup(func() {
		config.Set(oldConfig)
		config.InitializeCookies()
		templates = oldTemplates
	})
	cfg := config.Empty()
	cfg.Server.BasePath = "/wakapi"
	cfg.Security.InsecureCookies = true
	config.Set(cfg)
	config.InitializeCookies()
	Init()

	user := &models.User{ID: "user", Location: "UTC"}
	first := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	retained := &models.RangeByUser{First: models.CustomTime(first)}
	heartbeatService := new(mocks.HeartbeatServiceMock)
	heartbeatService.On("GetRangeByUser", user).Return(retained, nil)
	projectService := new(mocks.ProjectServiceMock)
	projectService.On("GetUserProjectStats", user, mock.Anything, mock.Anything, "", mock.Anything, false).Return(nil, nil)
	handler := NewProjectsHandler(nil, heartbeatService, projectService, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("/wakapi/summary", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/wakapi/projects", func(w http.ResponseWriter, r *http.Request) {
		middlewares.SetPrincipal(r, user)
		handler.GetIndex(w, r)
	})
	httpHandler := middlewares.NewSharedDataMiddleware()(mux)
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	request := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "http://example.com"+path, nil)
		for _, cookie := range jar.Cookies(req.URL) {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		httpHandler.ServeHTTP(response, req)
		jar.SetCookies(req.URL, response.Result().Cookies())
		return response
	}
	const projects = "/wakapi/projects"
	requireRedirect := func(path string, want url.Values) {
		t.Helper()
		response := request(path)
		require.Equal(t, http.StatusFound, response.Code)
		location, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)
		require.Equal(t, projects, location.Path)
		require.Equal(t, want, location.Query())
	}

	requireRedirect(projects, url.Values{"range": {"today"}})
	require.Empty(t, projectService.Calls)
	emptyToday := request(projects + "?range=today")
	require.Equal(t, http.StatusOK, emptyToday.Code)
	require.Contains(t, emptyToday.Body.String(), "No project activity today.")
	require.Contains(t, emptyToday.Body.String(), `href="projects?range=yesterday"`)
	require.Contains(t, emptyToday.Body.String(), `href="projects?range=7"`)
	require.Equal(t, http.StatusOK, request(projects+"?range=yesterday").Code)
	require.Equal(t, http.StatusNoContent, request("/wakapi/summary").Code)
	requireRedirect(projects+"?q=app&page=2", url.Values{"range": {"yesterday"}, "q": {"app"}, "page": {"2"}})
	require.Equal(t, http.StatusOK, request(projects+"?range=yesterday").Code)
	require.Len(t, projectService.Calls, 3)
	today := insightsMidnight(time.Now().UTC())
	require.Equal(t, today, projectService.Calls[0].Arguments.Get(1))
	require.Equal(t, today.AddDate(0, 0, 1), projectService.Calls[0].Arguments.Get(2))
	require.Equal(t, today.AddDate(0, 0, -1), projectService.Calls[2].Arguments.Get(1))
	require.Equal(t, today, projectService.Calls[2].Arguments.Get(2))

	require.Equal(t, http.StatusBadRequest, request(projects+"?range=invalid").Code)
	requireRedirect(projects, url.Values{"range": {"yesterday"}})
	require.Equal(t, http.StatusOK, request(projects+"?range=custom&start=2025-01-01&end=2025-01-07").Code)
	requireRedirect(projects, url.Values{"range": {"custom"}, "start": {"2025-01-01"}, "end": {"2025-01-07"}})

	require.Equal(t, http.StatusOK, request(projects+"?range=2025").Code)
	retained.First = models.CustomTime(first.AddDate(1, 0, 0))
	requireRedirect(projects+"?range=2025", url.Values{"range": {"today"}})

	response := request(projects + "?range=all")
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `name="range" value="all"`)
	require.NotContains(t, response.Body.String(), `aria-label="Projects pages"`)
	requireRedirect(projects, url.Values{"range": {"all"}})
}

func TestProjectsPageSortsBeforePagination(t *testing.T) {
	oldConfig, oldTemplates := config.Get(), templates
	t.Cleanup(func() {
		config.Set(oldConfig)
		templates = oldTemplates
	})
	config.Set(config.Empty())
	Init()

	user := &models.User{ID: "user", Location: "UTC"}
	heartbeatService := new(mocks.HeartbeatServiceMock)
	heartbeatService.On("GetRangeByUser", user).Return((*models.RangeByUser)(nil), nil)
	stats := []*models.ProjectStats{{Project: "Zulu"}, {Project: "Beta"}, {Project: "Alpha"}}
	projectService := new(mocks.ProjectServiceMock)
	projectService.On("GetUserProjectStats", user, mock.Anything, mock.Anything, "app", mock.Anything, false).Return(stats, nil)
	rollup := &projectRollupServiceStub{rollups: models.NewProjectRollups(map[string]time.Duration{"Alpha": 2 * time.Hour, "Beta": 3 * time.Hour, "Zulu": time.Hour}, nil, func(s string) string { return s }, nil)}
	handler := NewProjectsHandler(nil, heartbeatService, projectService, rollup)
	httpHandler := middlewares.NewSharedDataMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		middlewares.SetPrincipal(r, user)
		handler.GetIndex(w, r)
	}))

	for _, tc := range []struct {
		sort, first, next string
	}{{"time", "Beta", "Alpha"}, {"name", "Alpha", "Beta"}} {
		response := httptest.NewRecorder()
		httpHandler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/projects?range=today&q=app&page=1&page_size=2&view=list&sort="+tc.sort, nil))
		require.Equal(t, http.StatusOK, response.Code)
		body := response.Body.String()
		first, next := strings.Index(body, ">"+tc.first+"</a>"), strings.Index(body, ">"+tc.next+"</a>")
		require.GreaterOrEqual(t, first, 0)
		require.Greater(t, next, first)
		require.NotContains(t, body, ">Zulu</a>")
		require.Contains(t, body, "projects?page=2&amp;page_size=2&amp;q=app&amp;range=today&amp;sort="+tc.sort+"&amp;view=list")
		require.Contains(t, body, "projects_query=page%3D1%26page_size%3D2%26q%3Dapp%26range%3Dtoday%26sort%3D"+tc.sort+"%26view%3Dlist")
	}
	require.Equal(t, "Zulu", stats[0].Project, "the service's cached slice keeps its original order")

	// Search, Clear, range and date links go back to the first page by leaving page out; the page size stays.
	response := httptest.NewRecorder()
	httpHandler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/projects?range=today&q=app&page_size=2&view=list&sort=name", nil))
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	require.NotContains(t, body, ">Zulu</a>")
	require.Contains(t, body, "projects?page=2&amp;page_size=2&amp;q=app&amp;range=today&amp;sort=name&amp;view=list")
	require.Contains(t, body, `<input type="hidden" name="page_size" value="2">`)
}

func TestProjectsAllTimeLinksUseDates(t *testing.T) {
	oldConfig, oldTemplates := config.Get(), templates
	t.Cleanup(func() {
		config.Set(oldConfig)
		templates = oldTemplates
	})
	config.Set(config.Empty())
	Init()

	user := &models.User{ID: "user", Location: "UTC"}
	first := time.Date(2025, 1, 1, 15, 0, 0, 0, time.UTC)
	stats := []*models.ProjectStats{{Project: "app", Count: 1, First: models.CustomTime(first), Last: models.CustomTime(first)}}
	heartbeatService := new(mocks.HeartbeatServiceMock)
	projectService := new(mocks.ProjectServiceMock)
	heartbeatService.On("GetRangeByUser", user).Return(&models.RangeByUser{First: models.CustomTime(first)}, nil).Once()
	projectService.On("GetUserProjectStats", user, time.Time{}, time.Time{}, "", mock.Anything, false).Return(stats, nil).Once()

	handler := NewProjectsHandler(nil, heartbeatService, projectService, &projectRollupServiceStub{})
	httpHandler := middlewares.NewSharedDataMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		middlewares.SetPrincipal(r, user)
		handler.GetIndex(w, r)
	}))
	response := httptest.NewRecorder()
	httpHandler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/projects?range=all", nil))
	require.Equal(t, http.StatusOK, response.Code)

	// The summary page saves any interval param as the Dashboard's default range, so All time is sent as dates.
	body := response.Body.String()
	require.Contains(t, body, `href="summary?from=2025-01-01&amp;project=app&amp;`)
	require.Regexp(t, `projects_query=[^"]+&amp;to=\d{4}-\d{2}-\d{2}"`, body)
	require.NotContains(t, body, "interval=any")
	projectService.AssertExpectations(t)
}
