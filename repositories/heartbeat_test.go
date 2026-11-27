package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"gorm.io/gorm"
)

const (
	TestUserId         = "muety"
	TestCategoryCoding = "coding"
)

type HeartbeatRepositoryTestSuite struct {
	suite.Suite
	TestUser      *models.User
	TestStartTime time.Time
	TestDb        *gorm.DB
}

func (suite *HeartbeatRepositoryTestSuite) SetupSuite() {
	cfg := config.Empty()
	cfg.Db.Dialect = config.SQLDialectSqlite
	config.Set(cfg)

	db, err := gorm.Open(sqlite.Open(filepath.Join(suite.T().TempDir(), "wakapi_test.db")), &gorm.Config{})
	suite.Require().NoError(err)
	suite.Require().NoError(db.AutoMigrate(&models.User{}, &models.Heartbeat{}))

	suite.TestDb = db
	suite.TestUser = &models.User{ID: TestUserId}
	suite.TestStartTime = time.Date(2026, 9, 1, 12, 0, 0, 0, time.Local)
	suite.Require().NoError(db.Create(suite.TestUser).Error)

	// type, category and ai session are set via raw column update, because gorm would persist nil values as empty strings instead of NULL
	testHeartbeats := []struct {
		entity    string
		typ       any
		category  any
		aiSession any
	}{
		{"file_coding", models.HeartbeatTypeFile, TestCategoryCoding, nil},
		{"app_aicoding", models.HeartbeatTypeApp, models.HeartbeatCategoryAiCoding, "session-1"},
		{"app_coding", models.HeartbeatTypeApp, TestCategoryCoding, nil},
		{"file_aicoding", models.HeartbeatTypeFile, models.HeartbeatCategoryAiCoding, "session-1"},
		{"empty_empty", "", "", nil},
		{"app_null", models.HeartbeatTypeApp, nil, nil},
		{"null_aicoding", nil, models.HeartbeatCategoryAiCoding, "session-1"},
		{"null_null", nil, nil, nil},
		{"file_null", models.HeartbeatTypeFile, nil, nil},
		{"null_coding", nil, TestCategoryCoding, nil},
		// foreground activity that wakatime-cli relabels as ai coding because it happened near agent activity
		{"app_aicoding_nosession", models.HeartbeatTypeApp, models.HeartbeatCategoryAiCoding, nil},
		{"app_aicoding_emptysession", models.HeartbeatTypeApp, models.HeartbeatCategoryAiCoding, ""},
	}

	for i, h := range testHeartbeats {
		heartbeat := &models.Heartbeat{
			UserID:    TestUserId,
			Entity:    h.entity,
			Time:      models.CustomTime(suite.TestStartTime.Add(time.Duration(i) * time.Minute)),
			CreatedAt: models.CustomTime(suite.TestStartTime),
		}
		heartbeat.Hashed()
		suite.Require().NoError(db.Create(heartbeat).Error)
		suite.Require().NoError(db.Model(heartbeat).UpdateColumns(map[string]any{"type": h.typ, "category": h.category, "ai_session": h.aiSession}).Error)
	}
}

func (suite *HeartbeatRepositoryTestSuite) TearDownSuite() {
	if sqlDb, err := suite.TestDb.DB(); err == nil {
		sqlDb.Close()
	}
}

func TestHeartbeatRepositoryTestSuite(t *testing.T) {
	suite.Run(t, new(HeartbeatRepositoryTestSuite))
}

func (suite *HeartbeatRepositoryTestSuite) TestProjectStatsIncludeActivityWithoutLanguage() {
	from := suite.TestStartTime.Add(24 * time.Hour)
	for i, language := range []string{"Go", "", ""} {
		at := from.Add(time.Duration(i) * time.Minute)
		hb := &models.Heartbeat{
			UserID: suite.TestUser.ID, Project: "recent-project", Entity: "test",
			Language: language, Time: models.CustomTime(at), CreatedAt: models.CustomTime(at),
		}
		suite.Require().NoError(suite.TestDb.Create(hb.Hashed()).Error)
	}
	end := from.Add(time.Hour)
	boundary := &models.Heartbeat{
		UserID: suite.TestUser.ID, Project: "next-day", Entity: "test",
		Time: models.CustomTime(end), CreatedAt: models.CustomTime(end),
	}
	suite.Require().NoError(suite.TestDb.Create(boundary.Hashed()).Error)

	repo := NewHeartbeatRepository(suite.TestDb)
	stats, err := repo.GetUserProjectStats(suite.TestUser, from, end)
	suite.Require().NoError(err)
	suite.Require().Len(stats, 1)
	suite.Equal(int64(3), stats[0].Count)
	suite.Equal("Go", stats[0].TopLanguage)
	suite.True(stats[0].Last.T().Equal(from.Add(2 * time.Minute)))
}

func (suite *HeartbeatRepositoryTestSuite) TestHeartbeatRepository_GetAICodingStats() {
	db := suite.TestDb
	from := suite.TestStartTime.Add(time.Hour)
	to := from.Add(time.Hour)
	otherUser := &models.User{ID: "other-ai-user"}
	suite.Require().NoError(db.Create(otherUser).Error)

	for _, entry := range []struct {
		user     *models.User
		at       time.Time
		project  string
		category string
		lines    int
	}{
		{suite.TestUser, from, "app", "ai coding", 3},
		{suite.TestUser, from.Add(time.Minute), "app", "coding", 0},
		{suite.TestUser, from.Add(time.Minute), "other", "ai coding", 99},
		{suite.TestUser, to, "app", "ai coding", 99},
		{otherUser, from, "app", "ai coding", 99},
	} {
		hb := &models.Heartbeat{
			UserID: entry.user.ID, Entity: "file", Project: entry.project, Category: entry.category,
			Time: models.CustomTime(entry.at), CreatedAt: models.CustomTime(entry.at), AILineChanges: entry.lines,
		}
		if entry.category == "coding" {
			hb.HumanLineChanges = 4
		} else {
			hb.AIInputTokens = 2_100_000_000
			hb.AICachedInputTokens = 20
			hb.AIOutputTokens = 30
		}
		hb.Hashed()
		suite.Require().NoError(db.Create(hb).Error)
	}

	repo := NewHeartbeatRepository(db)
	stats, err := repo.GetAICodingStats(from, to, suite.TestUser, map[string][]string{"project": {"app"}})
	suite.Require().NoError(err)
	suite.Equal(models.AICodingStats{AILineChanges: 3, HumanLineChanges: 4, HumanReports: 1, AIInputTokens: 2_100_000_000, AICachedInputTokens: 20, AIOutputTokens: 30}, stats)

	stats, err = repo.GetAICodingStats(from, to, suite.TestUser, nil)
	suite.Require().NoError(err)
	suite.Equal(int64(4_200_000_000), stats.AIInputTokens)

	empty, err := repo.GetAICodingStats(from, to, suite.TestUser, map[string][]string{"project": {"missing"}})
	suite.Require().NoError(err)
	suite.False(empty.HasData())
	suite.False(empty.HasHumanLineChanges())
}

func (suite *HeartbeatRepositoryTestSuite) TestHeartbeatRepository_GetAICodingStats_NetZeroHumanLineChanges() {
	db := suite.TestDb
	from := suite.TestStartTime.Add(time.Hour)
	to := from.Add(time.Hour)

	for i, lines := range []int{2, -3, 1} {
		at := from.Add(time.Duration(i) * time.Minute)
		hb := &models.Heartbeat{
			UserID: suite.TestUser.ID, Entity: "net-zero-file", Project: "net-zero", Category: "coding",
			Time: models.CustomTime(at), CreatedAt: models.CustomTime(at), HumanLineChanges: lines,
		}
		hb.Hashed()
		suite.Require().NoError(db.Create(hb).Error)
	}

	stats, err := NewHeartbeatRepository(db).GetAICodingStats(from, to, suite.TestUser, map[string][]string{"project": {"net-zero"}})
	suite.Require().NoError(err)
	suite.Equal(int64(0), stats.HumanLineChanges)
	suite.Equal(int64(3), stats.HumanReports)
	suite.True(stats.HasHumanLineChanges())
	suite.True(stats.HasData())
}

func (suite *HeartbeatRepositoryTestSuite) TestGetLatestByFiltersRespectsCutoff() {
	from := suite.TestStartTime.Add(time.Hour)
	for _, heartbeat := range []models.Heartbeat{
		{Machine: "cutoff-laptop", Project: "expired", Time: models.CustomTime(from.Add(-time.Second))},
		{Machine: "cutoff-laptop", Project: "at-cutoff", Time: models.CustomTime(from)},
		{Machine: "cutoff-desktop", Project: "expired", Time: models.CustomTime(from.Add(time.Second))},
	} {
		heartbeat.UserID = suite.TestUser.ID
		heartbeat.Hashed()
		suite.Require().NoError(suite.TestDb.Create(&heartbeat).Error)
		suite.T().Cleanup(func() { suite.NoError(suite.TestDb.Delete(&heartbeat).Error) })
	}

	repo := NewHeartbeatRepository(suite.TestDb)
	latest, err := repo.GetLatestByFilters(suite.TestUser, map[string][]string{"machine": {"cutoff-laptop"}}, from)
	suite.Require().NoError(err)
	suite.Require().NotNil(latest)
	suite.Equal("at-cutoff", latest.Project)

	filters := map[string][]string{"machine": {"cutoff-laptop"}, "project": {"expired"}}
	latest, err = repo.GetLatestByFilters(suite.TestUser, filters, from)
	suite.Require().NoError(err)
	suite.Nil(latest)

	latest, err = repo.GetLatestByFilters(suite.TestUser, filters, time.Time{})
	suite.Require().NoError(err)
	suite.Require().NotNil(latest)
	suite.Equal("expired", latest.Project)
}

func (suite *HeartbeatRepositoryTestSuite) TestHeartbeatRepository_StreamWithinExcludingHeartbeats() {
	entities := suite.streamEntitiesExcluding(models.ExcludeFromDurations)

	assert.NotContains(suite.T(), entities, "app_aicoding")
	assert.Contains(suite.T(), entities, "file_coding")
	assert.Contains(suite.T(), entities, "app_coding")
	assert.Contains(suite.T(), entities, "file_aicoding")
	assert.Contains(suite.T(), entities, "empty_empty")
	assert.Contains(suite.T(), entities, "app_aicoding_nosession", "only agent heartbeats, which carry an ai session, are thinking time")
	assert.Contains(suite.T(), entities, "app_aicoding_emptysession")
}

func (suite *HeartbeatRepositoryTestSuite) TestHeartbeatRepository_StreamWithinExcludingHeartbeats_NullValues() {
	entities := suite.streamEntitiesExcluding(models.ExcludeFromDurations)

	assert.Contains(suite.T(), entities, "app_null")
	assert.Contains(suite.T(), entities, "null_aicoding")
	assert.Contains(suite.T(), entities, "null_null")
	assert.Contains(suite.T(), entities, "file_null")
	assert.Contains(suite.T(), entities, "null_coding")
}

func (suite *HeartbeatRepositoryTestSuite) streamEntitiesExcluding(exclusions []models.HeartbeatExclusionFilter) []string {
	sut := NewHeartbeatRepository(suite.TestDb)

	heartbeats, err := sut.StreamWithinExcludingHeartbeats(suite.TestStartTime.Add(-1*time.Hour), suite.TestStartTime.Add(1*time.Hour), suite.TestUser, exclusions)
	suite.Require().NoError(err)

	var entities []string
	for h := range heartbeats {
		entities = append(entities, h.Entity)
	}
	return entities
}

func (suite *HeartbeatRepositoryTestSuite) TestAILineChangesByModel() {
	from := suite.TestStartTime.Add(72 * time.Hour)
	to := from.Add(time.Hour)
	for _, sample := range []struct {
		at        time.Time
		model     string
		ai, human int
	}{
		{from, " claude-sonnet-5-5 ", 8, 0},
		{from.Add(time.Minute), "claude-sonnet-5-5", -8, 0},
		{from.Add(2 * time.Minute), "", 0, -3},
		{from.Add(3 * time.Minute), "gpt-6.1", 0, 0},
		{to, "gpt-6.1", 10, 12},
	} {
		hb := &models.Heartbeat{
			UserID: suite.TestUser.ID, Time: models.CustomTime(sample.at), CreatedAt: models.CustomTime(sample.at),
			Entity: "insights.sql", AIModel: sample.model, AILineChanges: sample.ai, HumanLineChanges: sample.human,
		}
		hb.Hashed()
		suite.Require().NoError(suite.TestDb.Create(hb).Error)
	}

	repo := NewHeartbeatRepository(suite.TestDb)
	rows, err := repo.GetAILineChangesByModel(from, to, suite.TestUser)
	suite.Require().NoError(err)
	suite.ElementsMatch([]models.AILineChangesByModel{
		{HumanLineChanges: -3, HumanReports: 1},
		{AIModel: "claude-sonnet-5-5", AIReports: 2},
	}, rows)
}

// The summary AI card, Insights line counts, AI report and Projects rollup count the same heartbeats:
// Claude, GPT and usage without a model, but not other model ids or editor-only families.
func (suite *HeartbeatRepositoryTestSuite) TestAIUsageRuleAgreesAcrossViews() {
	from := suite.TestStartTime.Add(500 * time.Hour)
	to := from.Add(time.Hour)
	var stored []*models.Heartbeat
	for i, hb := range []models.Heartbeat{
		{AIModel: "claude-opus-5-5", Editor: "Claude Code", AISession: "c1", AILineChanges: 10, AIInputTokens: 100, AICachedInputTokens: 40, AICacheWriteTokens: new(25), AIOutputTokens: 9},
		// Only cache writes still count as AI usage.
		{AIModel: "claude-opus-5-5", Editor: "Claude Code", AISession: "c1", AICacheWriteTokens: new(5)},
		{AIModel: "gpt-6.1", Editor: "Codex", AISession: "g1", AILineChanges: -3, AIInputTokens: 50, AIOutputTokens: 5},
		{AIModel: "gemini-3.1-flash-lite", Editor: "opencode", AISession: "x1", AILineChanges: 40, HumanLineChanges: 7, AIInputTokens: 900, AIOutputTokens: 90},
		{Editor: "Nemotron", AISession: "n1", AILineChanges: 20, AIInputTokens: 300, AIOutputTokens: 30},
		{Editor: "Zed", HumanLineChanges: 6},
	} {
		at := models.CustomTime(from.Add(time.Duration(i) * time.Minute))
		hb.UserID, hb.Project, hb.Category, hb.Entity, hb.Time, hb.CreatedAt = suite.TestUser.ID, "app", "ai coding", fmt.Sprintf("rule-%d", i), at, at
		suite.Require().NoError(suite.TestDb.Create(hb.Hashed()).Error)
		stored = append(stored, &hb)
	}
	want := models.AICodingStats{AILineChanges: 7, HumanLineChanges: 6, HumanReports: 1, AIInputTokens: 150, AICachedInputTokens: 40, AICacheWriteTokens: 30, AIOutputTokens: 14}
	repo := NewHeartbeatRepository(suite.TestDb)

	card, err := repo.GetAICodingStats(from, to, suite.TestUser, nil)
	suite.Require().NoError(err)
	suite.Equal(want, card)
	card, err = repo.GetAICodingStats(from, to, suite.TestUser, map[string][]string{"project": {"app"}})
	suite.Require().NoError(err)
	suite.Equal(want, card)

	changes, err := repo.GetAILineChangesByModel(from, to, suite.TestUser)
	suite.Require().NoError(err)
	suite.ElementsMatch([]models.AILineChangesByModel{
		{AIModel: "claude-opus-5-5", AILineChanges: 10, AIReports: 1},
		{AIModel: "gpt-6.1", AILineChanges: -3, AIReports: 1},
		{HumanLineChanges: 6, HumanReports: 1},
	}, changes)

	report, err := models.NewAIReport(from, to, func(yield func(*models.Heartbeat, error) bool) {
		for _, hb := range stored {
			if !yield(hb, nil) {
				return
			}
		}
	})
	suite.Require().NoError(err)
	suite.Equal(want, report.AICodingStats)

	activity, err := repo.GetProjectAIActivity(from, to, suite.TestUser, nil, nil)
	suite.Require().NoError(err)
	rollup := models.NewProjectRollups(nil, activity, func(project string) string { return project }, nil).Get("app")
	suite.Require().NotNil(rollup)
	suite.Equal(want, rollup.AICodingStats)

	// Input of heartbeats that did not report cache writes, which older Claude clients put inside input.
	writesInInput := make(map[string]int64)
	for _, a := range activity {
		writesInInput[a.AIModel] += a.CacheWritesInInputTokens
	}
	suite.Equal(int64(0), writesInInput["claude-opus-5-5"])
	suite.Equal(int64(50), writesInInput["gpt-6.1"])
}

func (suite *HeartbeatRepositoryTestSuite) TestDurationHeartbeatProjection() {
	from := suite.TestStartTime.Add(-time.Minute)
	to := suite.TestStartTime.Add(time.Hour)
	repo := NewHeartbeatRepository(suite.TestDb)
	all, err := repo.StreamWithinExcludingHeartbeats(from, to, suite.TestUser, models.ExcludeFromDurations)
	suite.Require().NoError(err)
	var expected, actual []*models.Duration
	for heartbeat := range all {
		expected = append(expected, models.NewDurationFromHeartbeat(heartbeat))
	}
	for heartbeat, err := range repo.StreamDurationHeartbeats(context.Background(), from, to, suite.TestUser, models.ExcludeFromDurations) {
		suite.Require().NoError(err)
		actual = append(actual, models.NewDurationFromHeartbeat(heartbeat))
	}
	suite.Equal(expected, actual)
}

func (suite *HeartbeatRepositoryTestSuite) TestStreamAIActivity() {
	from := suite.TestStartTime.Add(96 * time.Hour)
	to := from.Add(time.Hour)
	record := func(offset time.Duration, entity, category, session string, promptLength, humanLines int) {
		at := models.CustomTime(from.Add(offset))
		hb := &models.Heartbeat{
			UserID: suite.TestUser.ID, Entity: entity, Category: category, AISession: session, Time: at, CreatedAt: at,
			AIPromptLength: promptLength, HumanLineChanges: humanLines,
		}
		suite.Require().NoError(suite.TestDb.Create(hb.Hashed()).Error)
	}
	record(0, "prompt-only", "", "", 25, 0)
	record(time.Minute, "no-telemetry", "", "", 0, 0)
	record(2*time.Minute, "manual-lines", "", "", 0, -4)
	record(3*time.Minute, "review-only", "code reviewing", "exact-session", 0, 0)
	record(time.Hour, "outside-range", "", "", 100, 0)
	record(time.Hour, "review-outside-range", "code reviewing", "outside-session", 0, 0)

	matched := suite.collectAIActivity(NewHeartbeatRepository(suite.TestDb), from, to)
	suite.Require().Len(matched, 3)
	suite.Equal("prompt-only", matched[0].Entity)
	suite.Equal(25, matched[0].AIPromptLength)
	suite.Equal("manual-lines", matched[1].Entity)
	suite.Equal(-4, matched[1].HumanLineChanges)
	suite.Equal("review-only", matched[2].Entity)
	suite.Equal("code reviewing", matched[2].Category)
	suite.Equal("exact-session", matched[2].AISession)
}

func (suite *HeartbeatRepositoryTestSuite) TestExplicitReviewSessionsPersistIndependently() {
	from := suite.TestStartTime.Add(144 * time.Hour)
	record := func(session string) *models.Heartbeat {
		return (&models.Heartbeat{
			UserID: suite.TestUser.ID, Project: "repo", Entity: "file.go",
			Type: models.HeartbeatTypeFile, Category: models.HeartbeatCategoryCodeReviewing,
			Time: models.CustomTime(from), CreatedAt: models.CustomTime(from), AISession: session,
		}).Hashed()
	}

	repo := NewHeartbeatRepository(suite.TestDb)
	suite.Require().NoError(repo.InsertBatch([]*models.Heartbeat{
		record(""), record("first"), record("second"), record("first"),
	}))
	var sessions []string
	for _, heartbeat := range suite.collectAIActivity(repo, from, from.Add(time.Second)) {
		sessions = append(sessions, heartbeat.AISession)
	}
	suite.ElementsMatch([]string{"", "first", "second"}, sessions)
}

func (suite *HeartbeatRepositoryTestSuite) TestStreamAIActivityExplicitFollowUp() {
	from := suite.TestStartTime.Add(120 * time.Hour)
	to := from.Add(time.Hour)
	yes, no := true, false
	record := func(at time.Time, entity string, outcome *bool) *models.Heartbeat {
		return (&models.Heartbeat{
			UserID: suite.TestUser.ID, Project: "repo", AISession: "exact-session",
			Category: "coding", Type: models.HeartbeatTypeFile, Entity: entity,
			Time: models.CustomTime(at), CreatedAt: models.CustomTime(at), HumanFollowUp: outcome,
		}).Hashed()
	}
	plain := record(from, "file.go", nil)
	observed := record(from, "file.go", &no)
	suite.NotEqual(plain.Hash, observed.Hash)
	suite.Equal(observed.Hash, record(from, "file.go", &no).Hash)
	suite.NotEqual(observed.Hash, record(from, "file.go", &yes).Hash)

	repo := NewHeartbeatRepository(suite.TestDb)
	suite.Require().NoError(repo.InsertBatch([]*models.Heartbeat{plain, observed, record(from, "file.go", &no),
		record(from.Add(time.Minute), "second.go", &yes), record(to, "outside.go", &yes)}))
	streamed := suite.collectAIActivity(repo, from, to)
	suite.Require().Len(streamed, 3)
	var outcomes = make(map[string]*bool)
	absent := 0
	for _, heartbeat := range streamed {
		suite.Equal(suite.TestUser.ID, heartbeat.UserID)
		if heartbeat.HumanFollowUp == nil {
			absent++
		} else {
			outcomes[heartbeat.Entity] = heartbeat.HumanFollowUp
		}
	}
	suite.Equal(1, absent)
	suite.Equal(map[string]*bool{"file.go": &no, "second.go": &yes}, outcomes)
}

func (suite *HeartbeatRepositoryTestSuite) TestGetProjectAIActivity_Branches() {
	from := suite.TestStartTime.Add(320 * time.Hour)
	to := from.Add(time.Hour)
	record := func(offset time.Duration, branch string, tokens int) {
		at := models.CustomTime(from.Add(offset))
		hb := models.Heartbeat{UserID: suite.TestUser.ID, Project: "app", Branch: branch, Category: "ai coding", AISession: "s-" + branch,
			Entity: fmt.Sprintf("branch-entity-%d", offset), AIInputTokens: tokens, Time: at, CreatedAt: at}
		suite.Require().NoError(suite.TestDb.Create(hb.Hashed()).Error)
	}
	record(0, "main", 10)
	record(time.Minute, "feat/x", 20)
	record(2*time.Minute, "", 40)

	repo := NewHeartbeatRepository(suite.TestDb)
	all, err := repo.GetProjectAIActivity(from, to, suite.TestUser, nil, nil)
	suite.Require().NoError(err)
	suite.Len(all, 3, "no branch filter keeps every branch")

	activity, err := repo.GetProjectAIActivity(from, to, suite.TestUser, nil, []string{"main", "feat/x"})
	suite.Require().NoError(err)
	suite.ElementsMatch(withoutCacheWriteFigure(
		models.ProjectAIActivity{Project: "app", AISession: "s-main", AICodingStats: models.AICodingStats{AIInputTokens: 10}},
		models.ProjectAIActivity{Project: "app", AISession: "s-feat/x", AICodingStats: models.AICodingStats{AIInputTokens: 20}},
	), activity)

	activity, err = repo.GetProjectAIActivity(from, to, suite.TestUser, nil, []string{"-"})
	suite.Require().NoError(err)
	suite.Equal(withoutCacheWriteFigure(models.ProjectAIActivity{Project: "app", AISession: "s-", AICodingStats: models.AICodingStats{AIInputTokens: 40}}), activity, `"-" selects heartbeats without a branch, as in summary filters`)

	// The branch filter and rate periods apply in one query: a rate change between the two branch heartbeats
	// splits nothing that the filter left out.
	change := from.Add(30 * time.Second)
	activity, err = repo.GetProjectAIActivity(from, to, suite.TestUser, []time.Time{change}, []string{"main", "feat/x"})
	suite.Require().NoError(err)
	suite.ElementsMatch(withoutCacheWriteFigure(
		models.ProjectAIActivity{Project: "app", AISession: "s-main", AICodingStats: models.AICodingStats{AIInputTokens: 10}},
		models.ProjectAIActivity{Project: "app", AISession: "s-feat/x", AICodingStats: models.AICodingStats{AIInputTokens: 20}, RatePeriod: 1, RatesAt: change},
	), activity)
}

func (suite *HeartbeatRepositoryTestSuite) TestGetProjectAIActivity() {
	from := suite.TestStartTime.Add(312 * time.Hour)
	to := from.Add(time.Hour)
	yes := true
	var stored []*models.Heartbeat
	record := func(offset time.Duration, project, category, session string, hb models.Heartbeat) {
		at := models.CustomTime(from.Add(offset))
		hb.UserID, hb.Project, hb.Category, hb.AISession = suite.TestUser.ID, project, category, session
		hb.Entity, hb.Time, hb.CreatedAt = fmt.Sprintf("entity-%d", len(stored)), at, at
		suite.Require().NoError(suite.TestDb.Create(hb.Hashed()).Error)
		stored = append(stored, &hb)
	}
	record(0, "app", "ai coding", "s1", models.Heartbeat{AILineChanges: 10, AIInputTokens: 100, AICachedInputTokens: 40, AIOutputTokens: 9, AIPromptLength: 120})
	record(time.Minute, "app", "ai coding", "s1", models.Heartbeat{AILineChanges: -4, AIPromptLength: 30})
	record(2*time.Minute, "app", "ai coding", "s2", models.Heartbeat{AIOutputTokens: 5, AIPromptLength: 8})
	record(3*time.Minute, "app", "coding", "", models.Heartbeat{HumanLineChanges: 3})
	record(4*time.Minute, "app", "coding", "", models.Heartbeat{HumanLineChanges: -3})
	record(5*time.Minute, "app", "code reviewing", "s1", models.Heartbeat{AIInputTokens: 7})
	record(6*time.Minute, "app", "coding", "s1", models.Heartbeat{HumanFollowUp: &yes})
	record(7*time.Minute, "tokens-only", "ai coding", "s3", models.Heartbeat{AIInputTokens: 50, AIPromptLength: 15})
	record(8*time.Minute, "", "ai coding", "s4", models.Heartbeat{AIInputTokens: 11, AIPromptLength: 4})
	record(9*time.Minute, "plain", "coding", "", models.Heartbeat{})
	record(10*time.Minute, "app", "ai coding", "g1", models.Heartbeat{Editor: "Gemini", AILineChanges: 40, AIInputTokens: 900, AIPromptLength: 60})
	record(time.Hour, "app", "ai coding", "late", models.Heartbeat{AIInputTokens: 1000, AIPromptLength: 99})

	activity, err := NewHeartbeatRepository(suite.TestDb).GetProjectAIActivity(from, to, suite.TestUser, nil, nil)
	suite.Require().NoError(err)
	suite.ElementsMatch(withoutCacheWriteFigure(
		models.ProjectAIActivity{Project: "app", AISession: "s1", AICodingStats: models.AICodingStats{AILineChanges: 6, AIInputTokens: 100, AICachedInputTokens: 40, AIOutputTokens: 9}, AILineChurn: 14, Prompts: 2, PromptChars: 150},
		models.ProjectAIActivity{Project: "app", AISession: "s2", AICodingStats: models.AICodingStats{AIOutputTokens: 5}, Prompts: 1, PromptChars: 8},
		models.ProjectAIActivity{Project: "app", AICodingStats: models.AICodingStats{HumanReports: 2, AIInputTokens: 7}, HumanLineChurn: 6},
		models.ProjectAIActivity{Project: "tokens-only", AISession: "s3", AICodingStats: models.AICodingStats{AIInputTokens: 50}, Prompts: 1, PromptChars: 15},
		models.ProjectAIActivity{Project: "", AISession: "s4", AICodingStats: models.AICodingStats{AIInputTokens: 11}, Prompts: 1, PromptChars: 4},
		models.ProjectAIActivity{Project: "app", AISession: "g1", Editor: "Gemini", AICodingStats: models.AICodingStats{AILineChanges: 40, AIInputTokens: 900}, AILineChurn: 40, Prompts: 1, PromptChars: 60},
	), activity)

	// The rollup totals match the AI report built from the same heartbeats, which both leave Gemini out.
	rollups := models.NewProjectRollups(nil, activity, func(project string) string { return project }, nil)
	var totals models.ProjectRollup
	for _, rollup := range append(slices.Collect(maps.Values(rollups.Projects)), &rollups.Unattributed) {
		totals.AICodingStats = models.AICodingStats{
			AILineChanges:       totals.AILineChanges + rollup.AILineChanges,
			HumanLineChanges:    totals.HumanLineChanges + rollup.HumanLineChanges,
			HumanReports:        totals.HumanReports + rollup.HumanReports,
			AIInputTokens:       totals.AIInputTokens + rollup.AIInputTokens,
			AICachedInputTokens: totals.AICachedInputTokens + rollup.AICachedInputTokens,
			AICacheWriteTokens:  totals.AICacheWriteTokens + rollup.AICacheWriteTokens,
			AIOutputTokens:      totals.AIOutputTokens + rollup.AIOutputTokens,
		}
		totals.Prompts += rollup.Prompts
		totals.PromptChars += rollup.PromptChars
	}
	inRange := func(yield func(*models.Heartbeat, error) bool) {
		for _, hb := range stored[:len(stored)-1] {
			if !yield(hb, nil) {
				return
			}
		}
	}
	report, err := models.NewAIReport(from, to, inRange)
	suite.Require().NoError(err)
	suite.Equal(report.AICodingStats, totals.AICodingStats)
	suite.Equal(report.PromptCount, totals.Prompts)
	suite.Equal(report.PromptChars, totals.PromptChars)
	suite.Equal(report.SessionCount, rollups.Get("app").SessionCount()+rollups.Get("tokens-only").SessionCount()+rollups.Unattributed.SessionCount())
}

// withoutCacheWriteFigure sets the expectation for heartbeats stored without ai_cache_write_tokens:
// all their input may include cache writes.
func withoutCacheWriteFigure(rows ...models.ProjectAIActivity) []models.ProjectAIActivity {
	for i := range rows {
		rows[i].CacheWritesInInputTokens = rows[i].AIInputTokens
	}
	return rows
}

func (suite *HeartbeatRepositoryTestSuite) TestGetProjectAIActivityRatePeriods() {
	from := suite.TestStartTime.Add(400 * time.Hour)
	to := from.Add(time.Hour)
	// The last change is after the range, so it adds no period.
	changes := []time.Time{from.Add(10 * time.Minute), from.Add(20 * time.Minute), to.Add(time.Hour)}
	record := func(offset time.Duration, entity string, hb models.Heartbeat) {
		at := models.CustomTime(from.Add(offset))
		hb.UserID, hb.Project, hb.Category, hb.AISession, hb.AIModel = suite.TestUser.ID, "app", "ai coding", "s1", "claude-opus-5-5"
		hb.Entity, hb.Time, hb.CreatedAt = entity, at, at
		suite.Require().NoError(suite.TestDb.Create(hb.Hashed()).Error)
	}
	record(5*time.Minute, "before", models.Heartbeat{AIInputTokens: 100, AICachedInputTokens: 10, AIOutputTokens: 1})
	record(12*time.Minute, "first", models.Heartbeat{AIInputTokens: 200})
	record(15*time.Minute, "first-again", models.Heartbeat{AIInputTokens: 300})
	record(25*time.Minute, "second", models.Heartbeat{AIInputTokens: 400, AICachedInputTokens: 40, AICacheWriteTokens: new(30), AIOutputTokens: 4})
	record(26*time.Minute, "unsplit", models.Heartbeat{AIInputTokens: 50, AIOutputTokens: 5})
	// Heartbeats stored before cached input was reported have no cache split.
	suite.Require().NoError(suite.TestDb.Exec("UPDATE heartbeats SET ai_cached_input_tokens = NULL WHERE entity = ?", "unsplit").Error)

	activity, err := NewHeartbeatRepository(suite.TestDb).GetProjectAIActivity(from, to, suite.TestUser, changes, nil)
	suite.Require().NoError(err)
	row := func(period int, ratesAt time.Time, stats models.AICodingStats) models.ProjectAIActivity {
		return models.ProjectAIActivity{Project: "app", AISession: "s1", AIModel: "claude-opus-5-5", AICodingStats: stats, RatePeriod: period, RatesAt: ratesAt}
	}
	unsplit := row(2, changes[1], models.AICodingStats{AIInputTokens: 450, AICachedInputTokens: 40, AICacheWriteTokens: 30, AIOutputTokens: 9})
	unsplit.UnsplitInputTokens, unsplit.UnsplitOutputTokens = 50, 5
	unsplit.CacheWritesInInputTokens = 50 // "second" reported its cache writes
	suite.ElementsMatch(append(withoutCacheWriteFigure(
		row(0, time.Time{}, models.AICodingStats{AIInputTokens: 100, AICachedInputTokens: 10, AIOutputTokens: 1}),
		row(1, changes[0], models.AICodingStats{AIInputTokens: 500}),
	), unsplit), activity)
}

func (suite *HeartbeatRepositoryTestSuite) collectAIActivity(repo *HeartbeatRepository, from, to time.Time) []*models.Heartbeat {
	var heartbeats []*models.Heartbeat
	for heartbeat, err := range repo.StreamAIActivity(context.Background(), from, to, suite.TestUser) {
		suite.Require().NoError(err)
		heartbeats = append(heartbeats, heartbeat)
	}
	return heartbeats
}

// recordAIActivity stores count AI heartbeats one minute apart, starting at from.
func (suite *HeartbeatRepositoryTestSuite) recordAIActivity(from time.Time, prefix string, count int) {
	var heartbeats []*models.Heartbeat
	for i := range count {
		at := models.CustomTime(from.Add(time.Duration(i) * time.Minute))
		heartbeats = append(heartbeats, (&models.Heartbeat{
			UserID: suite.TestUser.ID, Entity: fmt.Sprintf("%s-%d", prefix, i), AISession: prefix, AILineChanges: 1,
			Time: at, CreatedAt: at,
		}).Hashed())
	}
	suite.Require().NoError(NewHeartbeatRepository(suite.TestDb).InsertBatch(heartbeats))
}

func (suite *HeartbeatRepositoryTestSuite) requireNoOpenRows() {
	sqlDB, err := suite.TestDb.DB()
	suite.Require().NoError(err)
	suite.Zero(sqlDB.Stats().InUse, "the AI activity read must release its connection")
}

func (suite *HeartbeatRepositoryTestSuite) TestStreamAIActivitySurfacesScanErrors() {
	from := suite.TestStartTime.Add(168 * time.Hour)
	suite.recordAIActivity(from, "scan-error", 3)
	// SQLite keeps the text as written, so scanning it into an int fails on the second row only.
	suite.Require().NoError(suite.TestDb.Exec("UPDATE heartbeats SET ai_input_tokens = 'not-a-number' WHERE entity = ?", "scan-error-1").Error)

	var entities []string
	var streamErr error
	for heartbeat, err := range NewHeartbeatRepository(suite.TestDb).StreamAIActivity(context.Background(), from, from.Add(time.Hour), suite.TestUser) {
		if err != nil {
			streamErr = err
			continue
		}
		entities = append(entities, heartbeat.Entity)
	}
	suite.Error(streamErr)
	suite.Equal([]string{"scan-error-0"}, entities, "rows after a failed scan must not be reported as success")
	suite.requireNoOpenRows()
}

func (suite *HeartbeatRepositoryTestSuite) TestStreamAIActivityCancellationReleasesRows() {
	from := suite.TestStartTime.Add(192 * time.Hour)
	suite.recordAIActivity(from, "cancelled", 5)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var entities []string
	var streamErr error
	for heartbeat, err := range NewHeartbeatRepository(suite.TestDb).StreamAIActivity(ctx, from, from.Add(time.Hour), suite.TestUser) {
		if err != nil {
			streamErr = err
			continue
		}
		entities = append(entities, heartbeat.Entity)
		cancel()
	}
	suite.ErrorIs(streamErr, context.Canceled)
	suite.Equal([]string{"cancelled-0"}, entities)
	suite.requireNoOpenRows()
}

func (suite *HeartbeatRepositoryTestSuite) TestStreamAIActivityEarlyStopReleasesRows() {
	from := suite.TestStartTime.Add(216 * time.Hour)
	suite.recordAIActivity(from, "early-stop", 5)

	var entities []string
	for heartbeat, err := range NewHeartbeatRepository(suite.TestDb).StreamAIActivity(context.Background(), from, from.Add(time.Hour), suite.TestUser) {
		suite.Require().NoError(err)
		entities = append(entities, heartbeat.Entity)
		if len(entities) == 2 {
			break
		}
	}
	suite.Equal([]string{"early-stop-0", "early-stop-1"}, entities, "rows must keep their time order")
	suite.requireNoOpenRows()
}

func (suite *HeartbeatRepositoryTestSuite) TestStreamDurationHeartbeatsCancellationReleasesRows() {
	from := suite.TestStartTime.Add(240 * time.Hour)
	suite.recordAIActivity(from, "duration-cancelled", 5)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var entities []string
	var streamErr error
	for heartbeat, err := range NewHeartbeatRepository(suite.TestDb).StreamDurationHeartbeats(ctx, from, from.Add(time.Hour), suite.TestUser, models.ExcludeFromDurations) {
		if err != nil {
			streamErr = err
			continue
		}
		entities = append(entities, heartbeat.Entity)
		cancel()
	}
	suite.ErrorIs(streamErr, context.Canceled)
	suite.Equal([]string{"duration-cancelled-0"}, entities)
	suite.requireNoOpenRows()
}

func (suite *HeartbeatRepositoryTestSuite) TestStreamDurationHeartbeatsEarlyStopReleasesRows() {
	from := suite.TestStartTime.Add(264 * time.Hour)
	suite.recordAIActivity(from, "duration-early-stop", 5)

	var entities []string
	for heartbeat, err := range NewHeartbeatRepository(suite.TestDb).StreamDurationHeartbeats(context.Background(), from, from.Add(time.Hour), suite.TestUser, models.ExcludeFromDurations) {
		suite.Require().NoError(err)
		suite.Equal(suite.TestUser.ID, heartbeat.UserID)
		entities = append(entities, heartbeat.Entity)
		if len(entities) == 2 {
			break
		}
	}
	suite.Equal([]string{"duration-early-stop-0", "duration-early-stop-1"}, entities, "rows must keep their time order")
	suite.requireNoOpenRows()
}

func (suite *HeartbeatRepositoryTestSuite) TestScanRowsWithStopsAtFirstScanError() {
	from := suite.TestStartTime.Add(288 * time.Hour)
	suite.recordAIActivity(from, "scan-with", 3)
	query := NewHeartbeatRepository(suite.TestDb).buildTimeFilteredQuery(suite.TestUser.ID, from, from.Add(time.Hour)).Select("entity")
	failure := errors.New("scan failed")
	scanned := 0

	var entities []string
	var streamErr error
	for entity, err := range scanRowsWith(context.Background(), query, func(rows *sql.Rows) (*string, error) {
		scanned++
		if scanned == 2 {
			return nil, failure
		}
		var entity string
		return &entity, rows.Scan(&entity)
	}) {
		if err != nil {
			streamErr = err
			continue
		}
		entities = append(entities, *entity)
	}
	suite.ErrorIs(streamErr, failure)
	suite.Equal([]string{"scan-with-0"}, entities, "rows after a failed scan must not be reported as success")
	suite.Equal(2, scanned, "reading stops at the first scan error")
	suite.requireNoOpenRows()
}

func (suite *HeartbeatRepositoryTestSuite) TestGetLatestByOriginAndUser() {
	db := suite.TestDb.Begin()
	suite.Require().NoError(db.Error)
	defer db.Rollback()
	repo := NewHeartbeatRepository(db)

	latest, err := repo.GetLatestByOriginAndUser("wakatime", suite.TestUser)
	suite.Require().NoError(err)
	suite.Nil(latest)

	for i, origin := range []string{"wakatime", "wakatime", "other"} {
		at := suite.TestStartTime.Add(time.Duration(i) * time.Hour)
		hb := &models.Heartbeat{UserID: suite.TestUser.ID, Origin: origin, Entity: "import", Time: models.CustomTime(at), CreatedAt: models.CustomTime(at)}
		suite.Require().NoError(db.Create(hb.Hashed()).Error)
	}
	latest, err = repo.GetLatestByOriginAndUser("wakatime", suite.TestUser)
	suite.Require().NoError(err)
	suite.Require().NotNil(latest)
	suite.True(latest.Time.T().Equal(suite.TestStartTime.Add(time.Hour)))
}

func (suite *HeartbeatRepositoryTestSuite) TestCountFallsBackFromFailedEstimate() {
	// SQLite has no MySQL information_schema, so the estimate fails.
	cfg := config.Empty()
	cfg.Db.Dialect = config.SQLDialectMysql
	repo := &HeartbeatRepository{BaseRepository: NewBaseRepository(suite.TestDb), config: cfg}
	exact, err := repo.Count(false)
	suite.Require().NoError(err)
	suite.Positive(exact)
	count, err := repo.Count(true)
	suite.Require().NoError(err)
	suite.Equal(exact, count)
}

func TestHeartbeatRepositoryCountReturnsQueryError(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "empty.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })

	cfg := config.Empty()
	repo := &HeartbeatRepository{BaseRepository: NewBaseRepository(db), config: cfg}
	for _, approximate := range []bool{false, true} {
		if approximate {
			cfg.Db.Dialect = config.SQLDialectMysql
		}
		_, err := repo.Count(approximate)
		assert.ErrorContains(t, err, "no such table: heartbeats")
	}
}

func TestHeartbeatRepository_SetProjectWhereMissing(t *testing.T) {
	cfg := config.Empty()
	cfg.Db.Dialect = config.SQLDialectSqlite
	config.Set(cfg)

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "wakapi_test.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.User{}, &models.Heartbeat{}))

	user, other := &models.User{ID: "alice"}, &models.User{ID: "bob"}
	require.NoError(t, db.Create(user).Error)
	require.NoError(t, db.Create(other).Error)

	start := time.Date(2026, 9, 1, 12, 0, 0, 0, time.Local)
	insert := func(u *models.User, entity, project string, i int) {
		hb := &models.Heartbeat{UserID: u.ID, Entity: entity, Project: project, Time: models.CustomTime(start.Add(time.Duration(i) * time.Minute))}
		require.NoError(t, db.Create(hb.Hashed()).Error)
	}
	insert(user, "rollcall.opsio.space", "", 0)
	insert(user, "rollcall.opsio.space", "", 1)
	insert(user, "rollcall.opsio.space", "already-set", 2)
	insert(user, "github.com", "", 3)
	insert(other, "rollcall.opsio.space", "", 4)

	sut := NewHeartbeatRepository(db)

	entities, err := sut.GetEntitiesWithoutProject(user)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"rollcall.opsio.space", "github.com"}, entities)

	updated, err := sut.SetProjectWhereMissing(user, []string{"rollcall.opsio.space"}, "rollcall")
	require.NoError(t, err)
	assert.Equal(t, int64(2), updated)

	projectsOf := func(u *models.User, entity string) []string {
		var projects []string
		require.NoError(t, db.Model(&models.Heartbeat{}).Where("user_id = ? AND entity = ?", u.ID, entity).Order("time").Pluck("project", &projects).Error)
		return projects
	}
	assert.Equal(t, []string{"rollcall", "rollcall", "already-set"}, projectsOf(user, "rollcall.opsio.space"), "only heartbeats without a project change")
	assert.Equal(t, []string{""}, projectsOf(user, "github.com"))
	assert.Equal(t, []string{""}, projectsOf(other, "rollcall.opsio.space"), "other users' heartbeats are untouched")

	updated, err = sut.SetProjectWhereMissing(user, nil, "rollcall")
	require.NoError(t, err)
	assert.Zero(t, updated)
}
