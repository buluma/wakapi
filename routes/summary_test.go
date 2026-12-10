package routes

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/middlewares"
	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/models/view"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestDashboardOverview(t *testing.T) {
	oldConfig, oldTemplates := config.Get(), templates
	t.Cleanup(func() {
		config.Set(oldConfig)
		templates = oldTemplates
	})
	cfg := config.Empty()
	config.Set(cfg)
	Init()

	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	vm := view.SummaryViewModel{
		SharedLoggedInViewModel: view.SharedLoggedInViewModel{
			SharedViewModel: view.NewSharedViewModel(cfg, nil),
			User:            &models.User{ID: "user", Location: "UTC", HasData: true},
		},
		Summary: &models.Summary{
			Projects: models.SummaryItems{{Type: models.SummaryProject, Key: "app", Total: 5400}},
		},
		SummaryParams: &models.SummaryParams{From: from, To: from.AddDate(0, 0, 1), Filters: &models.Filters{}},
		RawQuery:      "interval=yesterday",
	}

	response := httptest.NewRecorder()
	require.NoError(t, templates[config.SummaryTemplate].Execute(response, vm))
	body := response.Body.String()
	require.Contains(t, body, `href="summary?interval=yesterday&amp;project=app"`)
	require.Contains(t, body, "No coding time recorded")
	timeline := strings.Index(body, `id="chart-hourly"`)
	require.GreaterOrEqual(t, timeline, 0)
	require.Greater(t, strings.Index(body, `id="chart-projects"`), timeline)

	vm.RawQuery = "interval=yesterday&language=Go&machine=work"
	vm.AvailableFilters.LanguageNames = []string{"Go", "Rust"}
	response = httptest.NewRecorder()
	require.NoError(t, templates[config.SummaryTemplate].Execute(response, vm))
	body = response.Body.String()
	require.Contains(t, body, `aria-label="Remove Language: Go" href="summary?interval=yesterday&amp;machine=work"`)
	require.Contains(t, body, `href="summary?interval=yesterday">Clear filters`)
	require.Contains(t, body, `name="interval" value="yesterday"`)

	vm.Categories = models.SummaryItems{{Type: models.SummaryCategory, Key: "coding", Total: 5400}}
	response = httptest.NewRecorder()
	require.NoError(t, templates[config.SummaryTemplate].Execute(response, vm))
	require.Contains(t, response.Body.String(), "<dd>0%</dd>")
}

func TestReportNavigation(t *testing.T) {
	loc, err := time.LoadLocation("Africa/Nairobi")
	require.NoError(t, err)
	start := time.Date(2026, 12, 10, 0, 0, 0, 0, loc)
	window := reportWindow{Start: start, End: start.AddDate(0, 0, 2)}
	links := calendarReportLinks(window, "custom", "A & B")
	require.Equal(t, "summary?from=2026-12-10&project=A+%26+B&to=2026-12-12", links.Dashboard)
	require.Equal(t, "ai?end=2026-12-11&project=A+%26+B&range=custom&start=2026-12-10", links.AI)
	require.Equal(t, "insights?end=2026-12-11&range=custom&start=2026-12-10", links.Insights)

	// All time travels to the Dashboard as dates: an interval param would be saved as the Dashboard's default range.
	links = calendarReportLinks(window, "all", "-")
	require.Equal(t, "summary?from=2026-12-10&to=2026-12-12", links.Dashboard)
	require.Equal(t, "ai?range=all", links.AI)
	require.Equal(t, "insights?range=all", links.Insights)

	// Without a chosen range each page keeps its own default, and the Dashboard its saved interval.
	links = calendarReportLinks(window, "", "A & B")
	require.Equal(t, "summary?project=A+%26+B", links.Dashboard)
	require.Equal(t, "ai?project=A+%26+B", links.AI)
	require.Equal(t, "insights", links.Insights)
}

func TestDashboardReportLinks(t *testing.T) {
	tz, err := time.LoadLocation("Africa/Nairobi")
	require.NoError(t, err)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, tz) }
	now := day(2026, 12, 9).Add(10 * time.Hour)

	assert.Equal(t, "ai?end=2026-12-07&project=App+%26+Co&range=custom&start=2026-12-01",
		dashboardReportLinks(day(2026, 12, 1), day(2026, 12, 8), now, time.Time{}, "custom", "App & Co").AI, "the summary's exclusive end becomes the last day")
	assert.Equal(t, "ai?end=2026-12-09&project=app&range=custom&start=2025-01-01",
		dashboardReportLinks(day(2020, 1, 1), day(2026, 12, 10), now, day(2026, 11, 20).Add(15*time.Hour), "custom", "app").AI, "dates are kept within the report calendar bounds")
	assert.Equal(t, "ai?end=2026-12-09&project=app&range=custom&start=2026-12-09",
		dashboardReportLinks(day(2026, 12, 9), day(2026, 12, 10), now, now.Add(5*time.Hour), "custom", "app").AI, "days are compared, not times of day")
	assert.Equal(t, "ai?project=app", dashboardReportLinks(day(2026, 12, 10), day(2026, 12, 11), now, time.Time{}, "custom", "app").AI, "a range in the future keeps the report's default dates")
	assert.Equal(t, "ai?project=app&range=all",
		dashboardReportLinks(day(2026, 11, 20), day(2026, 12, 10), now, day(2026, 11, 20), "all", "app").AI, "All time stays All time")
}

func TestSummaryProjectDetails(t *testing.T) {
	oldConfig, oldTemplates := config.Get(), templates
	t.Cleanup(func() {
		config.Set(oldConfig)
		templates = oldTemplates
	})
	config.Set(config.Empty())
	Init()

	user := &models.User{ID: "user", Location: "UTC", HasData: true}
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	entities := models.SummaryItems{
		{Type: models.SummaryEntity, Key: "/home/me/app/routes/summary.go", Total: 5400},
		{Type: models.SummaryEntity, Key: "github.com", Total: 600},
		{Type: models.SummaryEntity, Key: "https://github.com/me/app/pull/1?secret=1", Total: 7200},
		{Type: models.SummaryEntity, Key: "Inbox - me@example.com", Total: 3600},
	}
	// Built like the service does, so the shared partial gets the estimated cost as well.
	rollups := models.NewProjectRollups(map[string]time.Duration{"app": 90 * time.Minute}, []models.ProjectAIActivity{
		{Project: "app", AISession: "s1", AICodingStats: models.AICodingStats{AILineChanges: 30}, AILineChurn: 30, Prompts: 4},
		{Project: "app", AICodingStats: models.AICodingStats{HumanLineChanges: 10, HumanReports: 1}, HumanLineChurn: 10},
		{Project: "app", AISession: "s1", AIModel: "gpt-6.2-sol", RatesAt: from, AICodingStats: models.AICodingStats{AIOutputTokens: 1_000_000}},
	}, func(project string) string { return project }, models.NewAIRates([]models.AIModelRate{
		{Model: "gpt-6.2-sol", EffectiveFromMs: from.UnixMilli(), Available: true, Prompt: 2, Completion: 10, CacheRead: 0.1, Multiplier: 1},
	}))

	for _, tc := range []struct {
		name     string
		query    string
		branches []string
		rollup   *projectRollupServiceStub
		want     []string
		unwanted []string
	}{
		{name: "AI summary, entity bubbles, and Projects return link", query: "project=app&projects_query=range%3Dyesterday%26q%3Dapp%26sort%3Dtime%26view%3Dlist%26page%3D2", rollup: &projectRollupServiceStub{rollups: rollups},
			want: []string{`id="project-ai-summary"`, "1 hrs 30 mins", "75%", "Prompt and token details", "Estimated AI cost", "$10.00", "Cost estimate details", "Avg. prompts per session with prompts",
				`href="ai?end=2025-01-01&amp;project=app&amp;range=custom&amp;start=2025-01-01"`,
				`href="projects?page=2&amp;q=app&amp;range=yesterday&amp;sort=time&amp;view=list"`,
				`id="entity-bubbles-container"`, `aria-label="summary.go, 1h 30m 00s"`, `title="/home/me/app/routes/summary.go · 1h 30m 00s"`,
				`<time datetime="PT600S">0h 10m 00s</time>`, `--bubble-size: 1`},
			unwanted: []string{`id="ai-coding-heading"`, "Branch <strong>"}},
		{name: "branch filter", query: "project=app&branch=main", branches: []string{"main"}, rollup: &projectRollupServiceStub{rollups: rollups},
			want: []string{"Branch <strong>main</strong>", `href="summary?from=2025-01-01&amp;project=app&amp;to=2025-01-02"`, `id="project-ai-summary"`}},
		{name: "rollup failure keeps the page", query: "project=app", rollup: &projectRollupServiceStub{err: errors.New("query failed")},
			want: []string{"Project time and AI activity are temporarily unavailable.", `id="entity-bubbles-container"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			summaryService := new(mocks.SummaryServiceMock)
			heartbeatService := new(mocks.HeartbeatServiceMock)
			durationService := new(mocks.DurationServiceMock)
			aliasService := new(mocks.AliasServiceMock)
			filtered := mock.MatchedBy(func(f *models.Filters) bool { return f != nil && f.Project.Exists() })
			summaryService.On("Aliased", from, to, user, mock.Anything, filtered, (*time.Duration)(nil), false).Return(&models.Summary{
				Projects: models.SummaryItems{{Type: models.SummaryProject, Key: "app", Total: 5400}},
				Branches: models.SummaryItems{{Type: models.SummaryBranch, Key: "main", Total: 5400}},
				Entities: entities,
			}, nil).Once()
			summaryService.On("Aliased", from, to, user, mock.Anything, (*models.Filters)(nil), (*time.Duration)(nil), false).Return(&models.Summary{
				Projects: models.SummaryItems{{Type: models.SummaryProject, Key: "app", Total: 5400}},
			}, nil).Once()
			heartbeatService.On("GetFirstByUser", user).Return(from, nil).Once()
			durationService.On("Get", mock.Anything, from, to, user, mock.Anything, (*time.Duration)(nil), false).Return(models.Durations{}, nil).Once()

			handler := NewSummaryHandler(summaryService, nil, heartbeatService, durationService, aliasService, nil, tc.rollup)
			httpHandler := middlewares.NewSharedDataMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				middlewares.SetPrincipal(r, user)
				handler.GetIndex(w, r)
			}))
			response := httptest.NewRecorder()
			httpHandler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/summary?from=2025-01-01&to=2025-01-02&"+tc.query, nil))

			require.Equal(t, http.StatusOK, response.Code)
			body := response.Body.String()
			require.Contains(t, body, "</html>")
			for _, want := range tc.want {
				assert.Contains(t, body, want)
			}
			for _, unwanted := range tc.unwanted {
				assert.NotContains(t, body, unwanted)
			}
			// Raw URLs and window titles never reach the page, neither the files chart's data nor the bubbles.
			assert.NotContains(t, body, "pull/1")
			assert.NotContains(t, body, "example.com")
			assert.Contains(t, body, `"key":"/home/me/app/routes/summary.go"`, "the files chart still gets file paths")
			// Raw URLs and window titles never reach the bubbles or their list.
			if start := strings.Index(body, `id="entity-bubbles-container"`); assert.GreaterOrEqual(t, start, 0) {
				bubbles := body[start : start+strings.Index(body[start:], "</section>")]
				assert.NotContains(t, bubbles, "pull/1")
				assert.NotContains(t, bubbles, "example.com")
			}
			assert.Equal(t, from, tc.rollup.from)
			assert.Equal(t, to, tc.rollup.to)
			assert.Equal(t, []string{"app"}, tc.rollup.projects)
			assert.Equal(t, tc.branches, tc.rollup.branches)
			summaryService.AssertNotCalled(t, "GetAICodingStats", mock.Anything)
		})
	}
}
