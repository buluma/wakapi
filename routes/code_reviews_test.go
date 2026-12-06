package routes

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/middlewares"
	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestSummarizeCodeReviews(t *testing.T) {
	alias := func(project string) string {
		if project == "repo-alias" {
			return "repo"
		}
		return project
	}
	durations := models.Durations{
		{Project: "repo", Category: models.HeartbeatCategoryCodeReviewing, Duration: 2 * time.Minute},
		{Project: "repo-alias", Category: models.HeartbeatCategoryCodeReviewing, Duration: time.Minute},
		{Project: "repo", Category: "coding", Duration: time.Hour},
		{Project: "without-heartbeat", Category: models.HeartbeatCategoryCodeReviewing, Duration: time.Hour},
	}
	result := summarizeCodeReviews(map[string]int64{"repo": 2, "repo-alias": 1, "solo": 2, "": 1}, durations, alias)
	require.Equal(t, 3*time.Minute, result.Duration)
	require.EqualValues(t, 6, result.Heartbeats)
	require.Equal(t, []codeReviewProject{
		{Name: "repo", Duration: 3 * time.Minute, Heartbeats: 3},
		{Name: "solo", Heartbeats: 2},
		{Heartbeats: 1},
	}, result.Projects)
	require.Equal(t, codeReviewStats{}, summarizeCodeReviews(nil, nil, alias))
}

func TestAIReportCodeReviewsUseSelectedRange(t *testing.T) {
	oldConfig, oldTemplates := config.Get(), templates
	t.Cleanup(func() {
		config.Set(oldConfig)
		templates = oldTemplates
	})
	cfg := config.Empty()
	config.Set(cfg)
	Init()

	tz, err := time.LoadLocation("Africa/Nairobi")
	require.NoError(t, err)
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, tz)
	to := from.AddDate(0, 0, 1)
	user := &models.User{ID: "reviewer", Location: tz.String()}

	for _, tc := range []struct {
		name      string
		heartbeat *models.Heartbeat
		duration  *models.Duration
		linked    bool
		want      []string
		excluded  bool
	}{
		{name: "review only", heartbeat: &models.Heartbeat{Project: "repo", Category: models.HeartbeatCategoryCodeReviewing},
			duration: &models.Duration{Project: "repo", Category: models.HeartbeatCategoryCodeReviewing, Duration: 2 * time.Minute},
			want:     []string{"Review heartbeats", "0 hrs 2 mins", "Repo"}},
		{name: "isolated heartbeat", heartbeat: &models.Heartbeat{Project: "repo", Category: models.HeartbeatCategoryCodeReviewing},
			want: []string{"Review heartbeats", "No timed activity", "Repo", "0 linked · 1 unattributed"}},
		{name: "explicit same-project link",
			heartbeat: &models.Heartbeat{Project: "repo", Category: models.HeartbeatCategoryCodeReviewing, AISession: "session"},
			linked:    true, want: []string{"1 eligible AI session", "100.0%", "1 linked · 0 unattributed"}},
		{name: "unknown project excluded from timed activity",
			heartbeat: &models.Heartbeat{Category: models.HeartbeatCategoryCodeReviewing},
			want:      []string{"Unknown project", "Excluded by project settings"}, excluded: true},
		{name: "empty range", want: []string{"No code-review heartbeats were recorded for these dates."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user.ExcludeUnknownProjects = tc.excluded
			heartbeatService := new(mocks.HeartbeatServiceMock)
			durationService := new(mocks.DurationServiceMock)
			aliasService := new(mocks.AliasServiceMock)
			var stream []*models.Heartbeat
			if tc.heartbeat != nil {
				stream = append(stream, tc.heartbeat)
				var durations models.Durations
				if tc.duration != nil {
					durations = append(durations, tc.duration)
				}
				filters := models.NewFiltersWith(models.SummaryCategory, models.HeartbeatCategoryCodeReviewing)
				durationService.On("Get", from, to, user, filters, (*time.Duration)(nil), false).Return(durations, nil).Once()
				if tc.heartbeat.Project != "" {
					aliasService.On("GetAliasOrDefault", user.ID, models.SummaryProject, "repo").Return("Repo", nil).Once()
				}
			}
			if tc.linked {
				stream = append(stream, &models.Heartbeat{Project: "repo", Category: models.HeartbeatCategoryAiCoding, AISession: "session", Time: models.CustomTime(from)})
			}
			heartbeatService.On("GetRangeByUser", user).Return(&models.RangeByUser{First: models.CustomTime(from)}, nil).Once()
			heartbeatService.On("StreamAIActivity", mock.Anything, from, to, user).Return(aiActivity(stream, nil)).Once()

			handler := NewSummaryHandler(nil, nil, heartbeatService, durationService, aliasService)
			httpHandler := middlewares.NewSharedDataMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				middlewares.SetPrincipal(r, user)
				handler.GetAIReport(w, r)
			}))
			response := httptest.NewRecorder()
			httpHandler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ai?range=custom&start=2025-01-01&end=2025-01-01", nil))
			require.Equal(t, http.StatusOK, response.Code)
			body := response.Body.String()
			require.Contains(t, body, "Recorded code review")
			require.Contains(t, body, "</html>")
			for _, want := range tc.want {
				require.Contains(t, body, want)
			}
			heartbeatService.AssertExpectations(t)
			durationService.AssertExpectations(t)
			aliasService.AssertExpectations(t)
		})
	}
}

// aiActivity yields heartbeats and then err, when one is given.
func aiActivity(heartbeats []*models.Heartbeat, err error) iter.Seq2[*models.Heartbeat, error] {
	return func(yield func(*models.Heartbeat, error) bool) {
		for _, heartbeat := range heartbeats {
			if !yield(heartbeat, nil) {
				return
			}
		}
		if err != nil {
			yield(nil, err)
		}
	}
}

func TestAIReportShowsErrorWhenActivityStreamFails(t *testing.T) {
	oldConfig, oldTemplates := config.Get(), templates
	t.Cleanup(func() {
		config.Set(oldConfig)
		templates = oldTemplates
	})
	config.Set(config.Empty())
	Init()

	user := &models.User{ID: "reviewer", Location: "UTC"}
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	heartbeatService := new(mocks.HeartbeatServiceMock)
	heartbeatService.On("GetRangeByUser", user).Return(&models.RangeByUser{First: models.CustomTime(from)}, nil).Once()
	partial := []*models.Heartbeat{{Project: "partial-repo", Category: models.HeartbeatCategoryCodeReviewing, Time: models.CustomTime(from)}}
	heartbeatService.On("StreamAIActivity", mock.MatchedBy(func(ctx context.Context) bool { return ctx != nil }), from, to, user).
		Return(aiActivity(partial, errors.New("scan failed"))).Once()

	handler := NewSummaryHandler(nil, nil, heartbeatService, new(mocks.DurationServiceMock), new(mocks.AliasServiceMock))
	httpHandler := middlewares.NewSharedDataMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		middlewares.SetPrincipal(r, user)
		handler.GetAIReport(w, r)
	}))
	response := httptest.NewRecorder()
	httpHandler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ai?range=custom&start=2025-01-01&end=2025-01-01", nil))

	require.Equal(t, http.StatusInternalServerError, response.Code)
	body := response.Body.String()
	require.Contains(t, body, "activity is temporarily unavailable.")
	require.NotContains(t, body, "Recorded code review", "a failed read must not render the report sections")
	require.NotContains(t, body, "partial-repo", "a failed read must not render partial results")
	heartbeatService.AssertExpectations(t)
}
