package services

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leandro-lugaresi/hub"
	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/repositories"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
	"gorm.io/gorm"
)

type HeartbeatServiceTestSuite struct {
	suite.Suite
	HeartbeatRepository *mocks.HeartbeatRepositoryMock
	ProjectRuleService  *mocks.ProjectRuleServiceMock
	eventBus            *hub.Hub
	sut                 *HeartbeatService
	user                *models.User
}

func (suite *HeartbeatServiceTestSuite) SetupSuite() {
	config.Set(config.Empty())
}

func (suite *HeartbeatServiceTestSuite) BeforeTest(suiteName, testName string) {
	originalEventBus := config.EventBus()
	suite.eventBus = hub.New()
	config.SetEventBus(suite.eventBus)

	suite.HeartbeatRepository = new(mocks.HeartbeatRepositoryMock)
	suite.ProjectRuleService = new(mocks.ProjectRuleServiceMock)
	suite.ProjectRuleService.On("GetByUser", mock.Anything).Return([]*models.ProjectRule{}, nil).Maybe()
	suite.sut = NewHeartbeatService(suite.HeartbeatRepository, new(mocks.LanguageMappingServiceMock), suite.ProjectRuleService)

	config.SetEventBus(originalEventBus)
	suite.user = &models.User{ID: "u1"}
}

func TestHeartbeatServiceTestSuite(t *testing.T) {
	suite.Run(t, new(HeartbeatServiceTestSuite))
}

func (suite *HeartbeatServiceTestSuite) publishHeartbeat(heartbeat *models.Heartbeat) {
	suite.eventBus.Publish(hub.Message{
		Name:   config.EventHeartbeatCreate,
		Fields: map[string]any{config.FieldPayload: heartbeat},
	})
}

func createTestHeartbeatAt(id uint64, userId, project string, timestamp time.Time) *models.Heartbeat {
	return &models.Heartbeat{ID: id, UserID: userId, Project: project, Branch: "main", Language: "Go", Time: models.CustomTime(timestamp)}
}

func (suite *HeartbeatServiceTestSuite) TestHeartbeatService_GetLatestByUser_Caches() {
	first := createTestHeartbeatAt(1, suite.user.ID, "p1", time.Unix(100, 0))
	second := createTestHeartbeatAt(2, suite.user.ID, "p2", time.Unix(200, 0))

	suite.HeartbeatRepository.On("GetLatestByUser", suite.user).Return(first, nil).Once()
	suite.HeartbeatRepository.On("GetLatestByUser", suite.user).Return(second, nil).Once()

	result, err := suite.sut.GetLatestByUser(suite.user, false)
	suite.Require().NoError(err)
	suite.Equal(uint64(1), result.ID)

	// served from cache, no second repository call
	result, err = suite.sut.GetLatestByUser(suite.user, false)
	suite.Require().NoError(err)
	suite.Equal(uint64(1), result.ID)

	// skipCache bypasses the cache, but refreshes it
	result, err = suite.sut.GetLatestByUser(suite.user, true)
	suite.Require().NoError(err)
	suite.Equal(uint64(2), result.ID)

	suite.HeartbeatRepository.AssertNumberOfCalls(suite.T(), "GetLatestByUser", 2)

	// the refreshed value is now what subsequent cached reads serve
	result, err = suite.sut.GetLatestByUser(suite.user, false)
	suite.Require().NoError(err)
	suite.Equal(uint64(2), result.ID)

	suite.HeartbeatRepository.AssertNumberOfCalls(suite.T(), "GetLatestByUser", 2)
	suite.HeartbeatRepository.AssertExpectations(suite.T())
}

func (suite *HeartbeatServiceTestSuite) TestHeartbeatService_GetLatestByUser_CachesEmptyResult() {
	suite.HeartbeatRepository.On("GetLatestByUser", suite.user).Return(&models.Heartbeat{}, nil).Once()

	for range 2 {
		result, err := suite.sut.GetLatestByUser(suite.user, false)
		suite.Require().NoError(err)
		suite.Zero(result.ID)
	}

	suite.HeartbeatRepository.AssertNumberOfCalls(suite.T(), "GetLatestByUser", 1)
}

func (suite *HeartbeatServiceTestSuite) TestHeartbeatService_GetLatestByUser_CacheRefreshedByHeartbeatEvents() {
	initial := createTestHeartbeatAt(1, suite.user.ID, "p1", time.Unix(100, 0))
	suite.HeartbeatRepository.On("GetLatestByUser", suite.user).Return(initial, nil).Once()

	result, err := suite.sut.GetLatestByUser(suite.user, false)
	suite.Require().NoError(err)
	suite.Equal(uint64(1), result.ID)

	suite.publishHeartbeat(createTestHeartbeatAt(2, suite.user.ID, "p2", time.Unix(200, 0)))

	suite.Eventually(func() bool {
		result, err := suite.sut.GetLatestByUser(suite.user, false)
		return err == nil && result.ID == 2 && result.Project == "p2"
	}, 2*time.Second, 20*time.Millisecond)

	// an older heartbeat must not overwrite a newer one
	suite.publishHeartbeat(createTestHeartbeatAt(3, suite.user.ID, "p0", time.Unix(50, 0)))
	time.Sleep(200 * time.Millisecond)

	result, err = suite.sut.GetLatestByUser(suite.user, false)
	suite.Require().NoError(err)
	suite.Equal(uint64(2), result.ID)

	suite.HeartbeatRepository.AssertNumberOfCalls(suite.T(), "GetLatestByUser", 1)
}

func (suite *HeartbeatServiceTestSuite) TestHeartbeatService_GetFirstByUser_FirstHeartbeatClearsEmptyCache() {
	first := time.Unix(100, 0)
	suite.HeartbeatRepository.On("GetRangeByUser", suite.user).Return(&models.RangeByUser{}, nil).Once()
	suite.HeartbeatRepository.On("GetRangeByUser", suite.user).Return(&models.RangeByUser{First: models.CustomTime(first)}, nil).Once()

	result, err := suite.sut.GetFirstByUser(suite.user)
	suite.Require().NoError(err)
	suite.True(result.IsZero())

	// A user's first heartbeat replaces the cached "no data".
	suite.publishHeartbeat(createTestHeartbeatAt(1, suite.user.ID, "p1", first))
	suite.Eventually(func() bool {
		result, err := suite.sut.GetFirstByUser(suite.user)
		return err == nil && result.Equal(first)
	}, 2*time.Second, 20*time.Millisecond)
	suite.HeartbeatRepository.AssertExpectations(suite.T())
}

func (suite *HeartbeatServiceTestSuite) TestHeartbeatService_LatestCacheNotEagerlyPopulatedByEvents() {
	suite.publishHeartbeat(createTestHeartbeatAt(1, suite.user.ID, "p1", time.Unix(100, 0)))

	// the entry for this user was never read before, so the cache should be empty and the repository consulted
	suite.HeartbeatRepository.On("GetLatestByUser", suite.user).Return(&models.Heartbeat{}, nil).Once()

	_, err := suite.sut.GetLatestByUser(suite.user, false)
	suite.Require().NoError(err)

	suite.HeartbeatRepository.AssertExpectations(suite.T())
}

func (suite *HeartbeatServiceTestSuite) TestHeartbeatService_LatestCacheKeepsProjectDimensionInSync() {
	repoResult := createTestHeartbeatAt(1, suite.user.ID, "p1", time.Unix(100, 0))
	suite.HeartbeatRepository.On("GetLatestByFilters", suite.user, map[string][]string{"project": {"p1"}}, time.Time{}).Return(repoResult, nil).Once()

	_, err := suite.sut.GetLatestByFilters(suite.user, models.NewFiltersWith(models.SummaryProject, "p1"), false, time.Time{})
	suite.Require().NoError(err)

	suite.publishHeartbeat(createTestHeartbeatAt(2, suite.user.ID, "p1", time.Unix(200, 0)))

	suite.Eventually(func() bool {
		result, err := suite.sut.GetLatestByFilters(suite.user, models.NewFiltersWith(models.SummaryProject, "p1"), false, time.Time{})
		return err == nil && result.ID == 2
	}, 2*time.Second, 20*time.Millisecond)

	suite.HeartbeatRepository.AssertNumberOfCalls(suite.T(), "GetLatestByFilters", 1)
}

func (suite *HeartbeatServiceTestSuite) TestHeartbeatService_GetLatestByFilters_CachesSingleProjectFilter() {
	repoResult := createTestHeartbeatAt(1, suite.user.ID, "p1", time.Unix(100, 0))
	suite.HeartbeatRepository.On("GetLatestByFilters", suite.user, map[string][]string{"project": {"p1"}}, time.Time{}).Return(repoResult, nil)

	for range 2 {
		result, err := suite.sut.GetLatestByFilters(suite.user, models.NewFiltersWith(models.SummaryProject, "p1"), false, time.Time{})
		suite.Require().NoError(err)
		suite.Equal(uint64(1), result.ID)
	}

	result, err := suite.sut.GetLatestByFilters(suite.user, models.NewFiltersWith(models.SummaryProject, "p1"), true, time.Time{})
	suite.Require().NoError(err)
	suite.Equal(uint64(1), result.ID)

	suite.HeartbeatRepository.AssertNumberOfCalls(suite.T(), "GetLatestByFilters", 2)
}

func (suite *HeartbeatServiceTestSuite) TestHeartbeatService_GetLatestByFilters_BypassesCacheWithCutoff() {
	filters := models.NewFiltersWith(models.SummaryProject, "p1")
	columns := map[string][]string{"project": {"p1"}}
	from := time.Unix(200, 0)
	old := createTestHeartbeatAt(1, suite.user.ID, "p1", time.Unix(100, 0))
	suite.HeartbeatRepository.On("GetLatestByFilters", suite.user, columns, time.Time{}).Return(old, nil).Once()
	suite.HeartbeatRepository.On("GetLatestByFilters", suite.user, columns, from).Return((*models.Heartbeat)(nil), nil).Once()

	result, err := suite.sut.GetLatestByFilters(suite.user, filters, false, time.Time{})
	suite.Require().NoError(err)
	suite.Equal(old, result)

	result, err = suite.sut.GetLatestByFilters(suite.user, filters, false, from)
	suite.Require().NoError(err)
	suite.Nil(result)

	result, err = suite.sut.GetLatestByFilters(suite.user, filters, false, time.Time{})
	suite.Require().NoError(err)
	suite.Equal(old, result)
	suite.HeartbeatRepository.AssertExpectations(suite.T())
}

func (suite *HeartbeatServiceTestSuite) TestHeartbeatService_GetLatestByFilters_FallsThroughForOtherFilterings() {
	repoResult := createTestHeartbeatAt(1, suite.user.ID, "p1", time.Unix(100, 0))
	suite.HeartbeatRepository.On("GetLatestByFilters", mock.Anything, mock.Anything, time.Time{}).Return(repoResult, nil)

	// multiple projects in the filter
	for range 2 {
		_, err := suite.sut.GetLatestByFilters(suite.user, models.NewFilterWithMultiple(models.SummaryProject, []string{"p1", "p2"}), false, time.Time{})
		suite.Require().NoError(err)
	}

	// project combined with another filter type
	for range 2 {
		_, err := suite.sut.GetLatestByFilters(suite.user, models.NewFiltersWith(models.SummaryProject, "p1").With(models.SummaryLanguage, "Go"), false, time.Time{})
		suite.Require().NoError(err)
	}

	// language-only filter
	_, err := suite.sut.GetLatestByFilters(suite.user, models.NewFiltersWith(models.SummaryLanguage, "Go"), false, time.Time{})
	suite.Require().NoError(err)

	suite.HeartbeatRepository.AssertNumberOfCalls(suite.T(), "GetLatestByFilters", 5)
}

func (suite *HeartbeatServiceTestSuite) TestHeartbeatService_GetLatestByFilters_CachesMissingRows() {
	suite.HeartbeatRepository.On("GetLatestByFilters", suite.user, map[string][]string{"project": {"p1"}}, time.Time{}).Return((*models.Heartbeat)(nil), nil).Once()

	for range 2 {
		result, err := suite.sut.GetLatestByFilters(suite.user, models.NewFiltersWith(models.SummaryProject, "p1"), false, time.Time{})
		suite.Require().NoError(err)
		suite.Nil(result)
	}

	suite.HeartbeatRepository.AssertNumberOfCalls(suite.T(), "GetLatestByFilters", 1)

	// once a heartbeat for that project arrives, the cached 'missing' sentinel must be upgraded to the real one
	suite.publishHeartbeat(createTestHeartbeatAt(2, suite.user.ID, "p1", time.Unix(200, 0)))

	suite.Eventually(func() bool {
		result, err := suite.sut.GetLatestByFilters(suite.user, models.NewFiltersWith(models.SummaryProject, "p1"), false, time.Time{})
		return err == nil && result != nil && result.ID == 2
	}, 2*time.Second, 20*time.Millisecond)

	suite.HeartbeatRepository.AssertNumberOfCalls(suite.T(), "GetLatestByFilters", 1)
}

func (suite *HeartbeatServiceTestSuite) TestInsertBatchKeepsCountsAccurateOnRetry() {
	db, err := gorm.Open(sqlite.Open(filepath.Join(suite.T().TempDir(), "heartbeats.db")), &gorm.Config{})
	suite.Require().NoError(err)
	suite.Require().NoError(db.AutoMigrate(&models.User{}, &models.Heartbeat{}))
	sqlDB, err := db.DB()
	suite.Require().NoError(err)
	suite.T().Cleanup(func() { suite.NoError(sqlDB.Close()) })

	suite.sut.repository = repositories.NewHeartbeatRepository(db)
	heartbeatAt := func(seconds int64) *models.Heartbeat {
		return createTestHeartbeatAt(0, suite.user.ID, "project", time.Unix(seconds, 0)).Hashed()
	}
	assertCounts := func(want int64) {
		total, err := suite.sut.Count(false)
		suite.Require().NoError(err)
		suite.Equal(want, total)
		count, err := suite.sut.CountByUser(suite.user)
		suite.Require().NoError(err)
		suite.Equal(want, count)
	}

	suite.Require().NoError(suite.sut.InsertBatch([]*models.Heartbeat{heartbeatAt(100)}))
	assertCounts(1)
	suite.Require().NoError(suite.sut.InsertBatch([]*models.Heartbeat{heartbeatAt(100), heartbeatAt(200)}))
	total := suite.sut.countCache.Get(suite.sut.countTotalCacheKey())
	user := suite.sut.countCache.Get(suite.sut.countByUserCacheKey(suite.user.ID))
	suite.Require().NotNil(total)
	suite.Require().NotNil(user)
	suite.EqualValues(2, total.Value())
	suite.EqualValues(2, user.Value())
	assertCounts(2)
	suite.Require().NoError(suite.sut.InsertBatch([]*models.Heartbeat{heartbeatAt(100), heartbeatAt(200)}))
	assertCounts(2)
}

func (suite *HeartbeatServiceTestSuite) TestInsertDoesNotWaitForCount() {
	started := make(chan struct{})
	release := make(chan struct{})
	suite.HeartbeatRepository.On("Count", false).Run(func(mock.Arguments) {
		close(started)
		<-release
	}).Return(int64(0), nil).Once()
	hb := createTestHeartbeatAt(0, suite.user.ID, "project", time.Unix(100, 0)).Hashed()
	suite.HeartbeatRepository.On("InsertBatchCounts", []*models.Heartbeat{hb}).Return(map[string]int64{suite.user.ID: 1}, nil).Once()

	countDone := make(chan struct{})
	go func() {
		defer close(countDone)
		_, _ = suite.sut.Count(false)
	}()
	<-started
	writeDone := make(chan error, 1)
	go func() { writeDone <- suite.sut.Insert(hb) }()
	select {
	case err := <-writeDone:
		suite.NoError(err)
	case <-time.After(time.Second):
		suite.Fail("insertion waited for the count query")
	}
	close(release)
	<-countDone
	suite.Nil(suite.sut.countCache.Get(suite.sut.countTotalCacheKey()), "a count that overlaps an insert must not populate the cache")
}

func (suite *HeartbeatServiceTestSuite) TestInsertBatchAppliesProjectRules() {
	suite.ProjectRuleService.ExpectedCalls = nil
	suite.ProjectRuleService.On("GetByUser", suite.user.ID).Return([]*models.ProjectRule{
		{Pattern: `^rollcall\.opsio\.space$`, Project: "rollcall"},
	}, nil)

	browsing := &models.Heartbeat{UserID: suite.user.ID, Entity: "rollcall.opsio.space", Time: models.CustomTime(time.Unix(100, 0))}
	withProject := &models.Heartbeat{UserID: suite.user.ID, Entity: "rollcall.opsio.space", Project: "client-sent", Time: models.CustomTime(time.Unix(200, 0))}
	unmatched := &models.Heartbeat{UserID: suite.user.ID, Entity: "github.com", Time: models.CustomTime(time.Unix(300, 0))}
	browsing.Hashed()
	hashBefore := browsing.Hash
	withProject.Hashed()
	unmatched.Hashed()
	suite.HeartbeatRepository.On("InsertBatchCounts", mock.Anything).Return(map[string]int64{suite.user.ID: 3}, nil).Once()

	suite.Require().NoError(suite.sut.InsertBatch([]*models.Heartbeat{browsing, withProject, unmatched}))

	suite.Equal("rollcall", browsing.Project, "a heartbeat without a project gets the matching rule's project")
	suite.Equal(hashBefore, browsing.Hash, "the deduplication hash stays the one of the heartbeat as sent")
	suite.Equal("client-sent", withProject.Project, "a project sent by the client is never overwritten")
	suite.Equal("", unmatched.Project)
}

func (suite *HeartbeatServiceTestSuite) TestApplyProjectRules() {
	suite.ProjectRuleService.ExpectedCalls = nil
	suite.ProjectRuleService.On("GetByUser", suite.user.ID).Return([]*models.ProjectRule{
		{Pattern: `^rollcall\.opsio\.space$`, Project: "rollcall"},
		{Pattern: `~/Documents/GitHub/([^/\s]+)`, Project: "$1"},
	}, nil)
	suite.HeartbeatRepository.On("GetEntitiesWithoutProject", suite.user).Return([]string{
		"rollcall.opsio.space", "github.com", "on_load.js — ~/Documents/GitHub/Streamline", "Project — ~/Documents/GitHub/Streamline",
	}, nil).Once()
	suite.HeartbeatRepository.On("SetProjectWhereMissing", suite.user, []string{"rollcall.opsio.space"}, "rollcall").Return(int64(176), nil).Once()
	suite.HeartbeatRepository.On("SetProjectWhereMissing", suite.user, []string{"on_load.js — ~/Documents/GitHub/Streamline", "Project — ~/Documents/GitHub/Streamline"}, "Streamline").Return(int64(7), nil).Once()

	updated, err := suite.sut.ApplyProjectRules(suite.user)

	suite.Require().NoError(err)
	suite.Equal(int64(183), updated)
	suite.HeartbeatRepository.AssertExpectations(suite.T())
}

func (suite *HeartbeatServiceTestSuite) TestApplyProjectRulesWithoutRules() {
	updated, err := suite.sut.ApplyProjectRules(suite.user)
	suite.Require().NoError(err)
	suite.Zero(updated)
	suite.HeartbeatRepository.AssertNotCalled(suite.T(), "GetEntitiesWithoutProject", mock.Anything)
}

// With language mappings, the summary AI card sums streamed heartbeats and applies the same AI usage
// rule as the database path.
func (suite *HeartbeatServiceTestSuite) TestGetAICodingStatsWithLanguageMappingsCountsOnlyClaudeAndGPT() {
	from, to := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	languageMappings := new(mocks.LanguageMappingServiceMock)
	languageMappings.On("ResolveByUser", suite.user.ID).Return(map[string]string{"tpl": "Go"}, nil)
	sut := NewHeartbeatService(suite.HeartbeatRepository, languageMappings, suite.ProjectRuleService)

	heartbeats := make(chan *models.Heartbeat, 5)
	for _, hb := range []*models.Heartbeat{
		{Entity: "a.go", Language: "Go", AIModel: "claude-opus-5-5", AILineChanges: 10, AIInputTokens: 100},
		{Entity: "b.go", Language: "Go", AIModel: "gpt-6.1", AILineChanges: -3, AIOutputTokens: 5},
		{Entity: "c.go", Language: "Go", AIModel: "gemini-3.1-flash-lite", AILineChanges: 40, AIInputTokens: 900},
		{Entity: "d.go", Language: "Go", Editor: "Nemotron", AILineChanges: 20},
		{Entity: "e.tpl", Editor: "Zed", HumanLineChanges: 6},
	} {
		heartbeats <- hb
	}
	close(heartbeats)
	suite.HeartbeatRepository.On("StreamWithinByFilters", from, to, suite.user, mock.Anything).Return(heartbeats, nil).Once()

	stats, err := sut.GetAICodingStats(from, to, suite.user, models.NewFiltersWith(models.SummaryLanguage, "Go"))

	suite.Require().NoError(err)
	suite.Equal(models.AICodingStats{AILineChanges: 7, HumanLineChanges: 6, HumanReports: 1, AIInputTokens: 100, AIOutputTokens: 5}, stats)
}
