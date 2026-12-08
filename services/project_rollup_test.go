package services

import (
	"errors"
	"testing"
	"time"

	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestProjectRollupService_Get(t *testing.T) {
	user := &models.User{ID: "user"}
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 7)

	summaryService := new(mocks.SummaryServiceMock)
	heartbeatService := new(mocks.HeartbeatServiceMock)
	aliasService := new(mocks.AliasServiceMock)
	summaryService.On("Aliased", from, to, user, mock.Anything, (*models.Filters)(nil), (*time.Duration)(nil), false).Return(&models.Summary{
		Projects: models.SummaryItems{
			// Summary items hold seconds in a time.Duration.
			{Type: models.SummaryProject, Key: "App", Total: 7200},
			{Type: models.SummaryProject, Key: "other", Total: 3600},
			{Type: models.SummaryProject, Key: models.UnknownSummaryKey, Total: 10800},
		},
	}, nil).Once()
	heartbeatService.On("GetProjectAIActivity", from, to, user, mock.Anything, []string(nil)).Return([]models.ProjectAIActivity{
		{Project: "app", AISession: "s1", AICodingStats: models.AICodingStats{AIInputTokens: 10}, Prompts: 1},
		{Project: "app-old", AISession: "s2", Prompts: 2},
		{Project: "other", AICodingStats: models.AICodingStats{AIOutputTokens: 5}},
		{Project: "", AICodingStats: models.AICodingStats{AIInputTokens: 3}},
	}, nil).Once()
	aliasService.On("GetAliasOrDefault", user.ID, models.SummaryProject, "app").Return("App", nil)
	aliasService.On("GetAliasOrDefault", user.ID, models.SummaryProject, "app-old").Return("App", nil)
	aliasService.On("GetAliasOrDefault", user.ID, models.SummaryProject, "other").Return("other", nil)

	rollups, err := NewProjectRollupService(heartbeatService, summaryService, aliasService).Get(from, to, user, []string{"App"})
	require.NoError(t, err)
	require.Len(t, rollups.Projects, 1, "only the requested projects are kept")
	app := rollups.Get("App")
	require.NotNil(t, app)
	assert.Equal(t, 2*time.Hour, app.Time)
	assert.Equal(t, int64(3), app.Prompts)
	assert.Equal(t, 2, app.SessionCount())
	assert.Equal(t, int64(3), rollups.Unattributed.AIInputTokens)
	summaryService.AssertExpectations(t)
	heartbeatService.AssertExpectations(t)
}

func TestProjectRollupService_GetErrors(t *testing.T) {
	user := &models.User{ID: "user"}
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)

	summaryService := new(mocks.SummaryServiceMock)
	heartbeatService := new(mocks.HeartbeatServiceMock)
	summaryService.On("Aliased", from, to, user, mock.Anything, (*models.Filters)(nil), (*time.Duration)(nil), false).Return((*models.Summary)(nil), errors.New("summary down")).Once()
	_, err := NewProjectRollupService(heartbeatService, summaryService, new(mocks.AliasServiceMock)).Get(from, to, user, nil)
	assert.ErrorContains(t, err, "summary down")

	summaryService.On("Aliased", from, to, user, mock.Anything, (*models.Filters)(nil), (*time.Duration)(nil), false).Return(&models.Summary{}, nil).Once()
	heartbeatService.On("GetProjectAIActivity", from, to, user, mock.Anything, []string(nil)).Return(nil, errors.New("query failed")).Once()
	_, err = NewProjectRollupService(heartbeatService, summaryService, new(mocks.AliasServiceMock)).Get(from, to, user, nil)
	assert.ErrorContains(t, err, "query failed")
}

func TestProjectRollupService_GetProject(t *testing.T) {
	user := &models.User{ID: "user"}
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 7)
	aliasService := new(mocks.AliasServiceMock)
	aliasService.On("GetAliasOrDefault", user.ID, models.SummaryProject, mock.Anything).Return("App", nil)

	t.Run("without branches it matches the projects overview", func(t *testing.T) {
		summaryService := new(mocks.SummaryServiceMock)
		heartbeatService := new(mocks.HeartbeatServiceMock)
		summaryService.On("Aliased", from, to, user, mock.Anything, (*models.Filters)(nil), (*time.Duration)(nil), false).Return(&models.Summary{
			Projects: models.SummaryItems{{Type: models.SummaryProject, Key: "App", Total: 3600}},
		}, nil).Twice()
		heartbeatService.On("GetProjectAIActivity", from, to, user, mock.Anything, []string(nil)).Return([]models.ProjectAIActivity{
			{Project: "app", AISession: "s1", AICodingStats: models.AICodingStats{AIInputTokens: 10}, Prompts: 2},
		}, nil).Twice()
		srv := NewProjectRollupService(heartbeatService, summaryService, aliasService)

		rollup, err := srv.GetProject(from, to, user, "App", nil)
		require.NoError(t, err)
		overview, err := srv.Get(from, to, user, []string{"App"})
		require.NoError(t, err)
		assert.Equal(t, overview.Get("App"), rollup)
		assert.Equal(t, time.Hour, rollup.Time)
		assert.Equal(t, int64(2), rollup.Prompts)
	})

	t.Run("branches filter time and AI activity", func(t *testing.T) {
		summaryService := new(mocks.SummaryServiceMock)
		heartbeatService := new(mocks.HeartbeatServiceMock)
		branchFilter := mock.MatchedBy(func(f *models.Filters) bool {
			return f != nil && assert.ObjectsAreEqual(models.OrFilter{"main"}, f.Branch) && !f.Project.Exists()
		})
		summaryService.On("Aliased", from, to, user, mock.Anything, branchFilter, (*time.Duration)(nil), false).Return(&models.Summary{
			Projects: models.SummaryItems{{Type: models.SummaryProject, Key: "App", Total: 1800}},
		}, nil).Once()
		heartbeatService.On("GetProjectAIActivity", from, to, user, models.DefaultAIRates().Changes(), []string{"main"}).Return([]models.ProjectAIActivity{
			{Project: "app", AISession: "s1", Prompts: 1},
		}, nil).Once()

		rollup, err := NewProjectRollupService(heartbeatService, summaryService, aliasService).GetProject(from, to, user, "App", []string{"main"})
		require.NoError(t, err)
		assert.Equal(t, 30*time.Minute, rollup.Time)
		assert.Equal(t, int64(1), rollup.Prompts)
		summaryService.AssertExpectations(t)
		heartbeatService.AssertExpectations(t)
	})

	t.Run("a project without activity gets an empty rollup", func(t *testing.T) {
		summaryService := new(mocks.SummaryServiceMock)
		heartbeatService := new(mocks.HeartbeatServiceMock)
		summaryService.On("Aliased", from, to, user, mock.Anything, (*models.Filters)(nil), (*time.Duration)(nil), false).Return(&models.Summary{}, nil).Once()
		heartbeatService.On("GetProjectAIActivity", from, to, user, mock.Anything, []string(nil)).Return(nil, nil).Once()

		rollup, err := NewProjectRollupService(heartbeatService, summaryService, aliasService).GetProject(from, to, user, "quiet", nil)
		require.NoError(t, err)
		assert.Equal(t, &models.ProjectRollup{Project: "quiet"}, rollup)
	})
}
