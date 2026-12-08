package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

var reviewFilters = models.NewFiltersWith(models.SummaryCategory, models.HeartbeatCategoryCodeReviewing)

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
	require.Equal(t, []models.CodeReviewProject{
		{Name: "repo", Duration: 3 * time.Minute, Heartbeats: 3},
		{Name: "solo", Heartbeats: 2},
		{Heartbeats: 1},
	}, result.Projects)
	require.Equal(t, models.CodeReviewStats{}, summarizeCodeReviews(nil, nil, alias))
}

func aiReportWindow(t *testing.T) (*models.User, time.Time, time.Time) {
	t.Helper()
	tz, err := time.LoadLocation("Africa/Nairobi")
	require.NoError(t, err)
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, tz)
	return &models.User{ID: "reviewer", Location: tz.String()}, from, from.AddDate(0, 0, 1)
}

func TestAIReportService_Get(t *testing.T) {
	user, from, to := aiReportWindow(t)
	review := &models.Heartbeat{Project: "repo", Category: models.HeartbeatCategoryCodeReviewing, AISession: "session", Time: models.CustomTime(from)}
	aiCoding := &models.Heartbeat{Project: "repo", Category: models.HeartbeatCategoryAiCoding, AISession: "session", Time: models.CustomTime(from)}
	reviewTime := models.Durations{{Project: "repo", Category: models.HeartbeatCategoryCodeReviewing, Duration: 2 * time.Minute}}

	for _, tc := range []struct {
		name        string
		stream      []*models.Heartbeat
		durations   models.Durations
		durationErr error
		aliasErr    error
		want        models.CodeReviewStats
		linked      int64
	}{
		{name: "no review heartbeats skips review time", stream: []*models.Heartbeat{aiCoding}},
		{name: "reviewed time with alias and attribution", stream: []*models.Heartbeat{review, aiCoding}, durations: reviewTime, linked: 1,
			want: models.CodeReviewStats{Duration: 2 * time.Minute, Heartbeats: 1, Projects: []models.CodeReviewProject{{Name: "Repo", Duration: 2 * time.Minute, Heartbeats: 1}}}},
		{name: "no timed activity is zero, not unavailable", stream: []*models.Heartbeat{review},
			want: models.CodeReviewStats{Heartbeats: 1, Projects: []models.CodeReviewProject{{Name: "Repo", Heartbeats: 1}}}},
		{name: "duration failure marks time unavailable", stream: []*models.Heartbeat{review}, durationErr: errors.New("cache down"),
			want: models.CodeReviewStats{Heartbeats: 1, Projects: []models.CodeReviewProject{{Name: "Repo", Heartbeats: 1}}, TimeUnavailable: true}},
		{name: "alias failure falls back to the project name", stream: []*models.Heartbeat{review}, durations: reviewTime, aliasErr: errors.New("alias down"),
			want: models.CodeReviewStats{Duration: 2 * time.Minute, Heartbeats: 1, Projects: []models.CodeReviewProject{{Name: "repo", Duration: 2 * time.Minute, Heartbeats: 1}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), struct{}{}, tc.name)
			heartbeatService := new(mocks.HeartbeatServiceMock)
			durationService := new(mocks.DurationServiceMock)
			aliasService := new(mocks.AliasServiceMock)
			// The window reaches the reads unchanged, so account-local day boundaries set by the caller hold.
			heartbeatService.On("StreamAIActivity", ctx, from, to, user).Return(streamSlice(tc.stream)).Once()
			if len(tc.want.Projects) > 0 {
				durations := tc.durations
				if durations == nil {
					durations = models.Durations{}
				}
				// Cached durations, not a recompute: the duration service fills a missing tail itself.
				durationService.On("Get", mock.Anything, from, to, user, reviewFilters, (*time.Duration)(nil), false).Return(durations, tc.durationErr).Once()
				aliasService.On("GetAliasOrDefault", user.ID, models.SummaryProject, "repo").Return("Repo", tc.aliasErr).Once()
			}

			report, reviews, err := NewAIReportService(heartbeatService, durationService, aliasService).Get(ctx, from, to, user, "")
			require.NoError(t, err)
			require.Equal(t, tc.want, reviews)
			require.Equal(t, tc.linked, report.ReviewAttribution.LinkedHeartbeats)
			heartbeatService.AssertExpectations(t)
			durationService.AssertExpectations(t)
			aliasService.AssertExpectations(t)
		})
	}
}

func TestAIReportService_Get_ReturnsReadError(t *testing.T) {
	user, from, to := aiReportWindow(t)
	heartbeatService := new(mocks.HeartbeatServiceMock)
	durationService := new(mocks.DurationServiceMock)
	partial := []*models.Heartbeat{{Project: "repo", Category: models.HeartbeatCategoryCodeReviewing, Time: models.CustomTime(from)}}
	heartbeatService.On("StreamAIActivity", mock.Anything, from, to, user).Return(streamSliceThenError(partial, errors.New("scan failed"))).Once()

	report, reviews, err := NewAIReportService(heartbeatService, durationService, new(mocks.AliasServiceMock)).Get(context.Background(), from, to, user, "")
	require.EqualError(t, err, "scan failed")
	require.Equal(t, models.AIReport{}, report)
	require.Equal(t, models.CodeReviewStats{}, reviews)
	durationService.AssertNotCalled(t, "Get", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// Review time comes from the duration cache: a missing tail is computed live, while a gap
// inside the cached history stays uncounted (Insights recomputes instead to cover such gaps).
func TestAIReportService_Get_CachedReviewTimeWithHistoricalGapAndMissingTail(t *testing.T) {
	user, from, _ := aiReportWindow(t)
	to := from.AddDate(0, 0, 3)
	at := func(day, minute int) time.Time {
		return from.AddDate(0, 0, day).Add(10*time.Hour + time.Duration(minute)*time.Minute)
	}
	reviewAt := func(day, minute int) *models.Heartbeat {
		return &models.Heartbeat{UserID: user.ID, Project: "repo", Category: models.HeartbeatCategoryCodeReviewing, Time: models.CustomTime(at(day, minute))}
	}

	heartbeatService := new(mocks.HeartbeatServiceMock)
	durationRepository := new(mocks.DurationRepositoryMock)
	languageMappingService := new(mocks.LanguageMappingServiceMock)
	aliasService := new(mocks.AliasServiceMock)
	languageMappingService.On("ResolveByUser", user.ID).Return(map[string]string{}, nil)
	aliasService.On("GetAliasOrDefault", user.ID, models.SummaryProject, "repo").Return("repo", nil).Once()

	// Reviews on day 1 (cached), day 2 (missing from the cache) and day 3 (after the newest cached duration).
	heartbeatService.On("StreamAIActivity", mock.Anything, from, to, user).
		Return(streamSlice([]*models.Heartbeat{reviewAt(0, 0), reviewAt(1, 0), reviewAt(2, 0), reviewAt(2, 3)})).Once()
	cached := &models.Duration{UserID: user.ID, Project: "repo", Category: models.HeartbeatCategoryCodeReviewing, Time: models.CustomTime(at(0, 0)), Duration: 2 * time.Minute}
	durationRepository.On("GetAllWithinByFilters", from, to, user, map[string][]string{"category": {models.HeartbeatCategoryCodeReviewing}}).
		Return([]*models.Duration{cached}, nil).Once()
	latest := &models.Duration{UserID: user.ID, Project: "other", Time: models.CustomTime(at(1, 30)), Duration: time.Minute}
	durationRepository.On("GetLatestByUser", user).Return(latest, nil).Once()
	heartbeatService.On("StreamAllWithinExcludingHeartbeats", mock.Anything, latest.TimeEnd().Add(time.Second), to, user, models.ExcludeFromDurations).
		Return(streamSlice([]*models.Heartbeat{reviewAt(2, 0), reviewAt(2, 3)})).Once()

	durationService := NewDurationService(durationRepository, heartbeatService, new(mocks.UserServiceMock), languageMappingService)
	_, reviews, err := NewAIReportService(heartbeatService, durationService, aliasService).Get(context.Background(), from, to, user, "")
	require.NoError(t, err)
	require.Equal(t, models.CodeReviewStats{
		Duration:   5 * time.Minute, // 2 cached + 3 from the live tail; the day-2 gap adds none
		Heartbeats: 4,
		Projects:   []models.CodeReviewProject{{Name: "repo", Duration: 5 * time.Minute, Heartbeats: 4}},
	}, reviews)
	heartbeatService.AssertExpectations(t)
	durationRepository.AssertExpectations(t)
}

func TestAIReportService_Get_Project(t *testing.T) {
	user, from, to := aiReportWindow(t)
	at := models.CustomTime(from)
	heartbeatService := new(mocks.HeartbeatServiceMock)
	durationService := new(mocks.DurationServiceMock)
	aliasService := new(mocks.AliasServiceMock)
	heartbeatService.On("StreamAIActivity", mock.Anything, from, to, user).Return(streamSlice([]*models.Heartbeat{
		{Project: "app", Category: models.HeartbeatCategoryAiCoding, Editor: "Claude Code", AIModel: "claude-opus-5-5", AISession: "s1", AIInputTokens: 10, Time: at},
		{Project: "app-old", Category: models.HeartbeatCategoryAiCoding, Editor: "Claude Code", AIModel: "claude-opus-5-5", AISession: "s2", AIInputTokens: 20, Time: at},
		{Project: "other", Category: models.HeartbeatCategoryAiCoding, Editor: "Claude Code", AIModel: "claude-opus-5-5", AISession: "s3", AIInputTokens: 40, Time: at},
		{Project: "", Category: models.HeartbeatCategoryAiCoding, Editor: "Claude Code", AIModel: "claude-opus-5-5", AISession: "s4", AIInputTokens: 80, Time: at},
		{Project: "app", Category: models.HeartbeatCategoryCodeReviewing, Time: at},
		{Project: "other", Category: models.HeartbeatCategoryCodeReviewing, Time: at},
	})).Once()
	aliasService.On("GetAliasOrDefault", user.ID, models.SummaryProject, "app").Return("App", nil)
	aliasService.On("GetAliasOrDefault", user.ID, models.SummaryProject, "app-old").Return("App", nil)
	aliasService.On("GetAliasOrDefault", user.ID, models.SummaryProject, "other").Return("other", nil)
	durationService.On("Get", mock.Anything, from, to, user, reviewFilters, (*time.Duration)(nil), false).Return(models.Durations{
		{Project: "app", Category: models.HeartbeatCategoryCodeReviewing, Duration: time.Minute},
		{Project: "other", Category: models.HeartbeatCategoryCodeReviewing, Duration: time.Hour},
	}, nil).Once()

	report, reviews, err := NewAIReportService(heartbeatService, durationService, aliasService).Get(context.Background(), from, to, user, "App")
	require.NoError(t, err)
	require.Equal(t, int64(30), report.AIInputTokens, "only heartbeats whose project aliases to the filter count")
	require.Equal(t, 2, report.SessionCount)
	require.Equal(t, models.CodeReviewStats{Duration: time.Minute, Heartbeats: 1, Projects: []models.CodeReviewProject{{Name: "App", Duration: time.Minute, Heartbeats: 1}}}, reviews)
}
