package repositories

import (
	"context"
	"database/sql"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/duke-git/lancet/v2/condition"
	conf "github.com/muety/wakapi/config"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/utils"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

type HeartbeatRepository struct {
	BaseRepository
	config *conf.Config
}

func NewHeartbeatRepository(db *gorm.DB) *HeartbeatRepository {
	return &HeartbeatRepository{BaseRepository: NewBaseRepository(db), config: conf.Get()}
}

// Use with caution!!
func (r *HeartbeatRepository) GetAll() ([]*models.Heartbeat, error) {
	var heartbeats []*models.Heartbeat
	if err := r.db.Find(&heartbeats).Error; err != nil {
		return nil, err
	}
	return heartbeats, nil
}

func (r *HeartbeatRepository) InsertBatch(heartbeats []*models.Heartbeat) error {
	return InsertBatchChunked[*models.Heartbeat](heartbeats, &models.Heartbeat{}, r.db, false)
}

// InsertBatchCounts reports committed inserts per user. A nil map means the
// dialect cannot distinguish duplicate no-ops from inserts in RowsAffected.
func (r *HeartbeatRepository) InsertBatchCounts(heartbeats []*models.Heartbeat) (map[string]int64, error) {
	if dialect, ok := r.db.Dialector.(*mysql.Dialector); ok &&
		(dialect.DSNConfig == nil || dialect.DSNConfig.ClientFoundRows || dialect.Conn != nil) {
		return nil, r.InsertBatch(heartbeats)
	}

	byUser := make(map[string][]*models.Heartbeat)
	for _, heartbeat := range heartbeats {
		byUser[heartbeat.UserID] = append(byUser[heartbeat.UserID], heartbeat)
	}
	counts := make(map[string]int64, len(byUser))
	err := r.db.Transaction(func(tx *gorm.DB) error {
		for _, user := range slices.Sorted(maps.Keys(byUser)) {
			for chunk := range slices.Chunk(byUser[user], chunkSize) {
				count, err := insertBatch(chunk, &models.Heartbeat{}, tx)
				if err != nil {
					return err
				}
				counts[user] += count
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return counts, nil
}

// ResetPostgresSequence advances the destination sequence past the IDs preserved by migration.
func (r *HeartbeatRepository) ResetPostgresSequence() error {
	var sequenceValue int64
	return r.db.Raw(`
		SELECT setval(pg_get_serial_sequence('heartbeats', 'id')::regclass,
			GREATEST(MAX(id), 1), COALESCE(MAX(id) >= 1, false))
		FROM heartbeats
	`).Row().Scan(&sequenceValue)
}

func (r *HeartbeatRepository) GetLatestByUser(user *models.User) (*models.Heartbeat, error) {
	var heartbeat models.Heartbeat
	q := r.db.
		Model(&models.Heartbeat{}).
		Where(&models.Heartbeat{UserID: user.ID}).
		Limit(1)
	q = r.queryAddTimeSorting(q, true)
	if err := q.Scan(&heartbeat).Error; err != nil {
		return nil, err
	}
	return &heartbeat, nil
}

func (r *HeartbeatRepository) GetLatestByOriginAndUser(origin string, user *models.User) (*models.Heartbeat, error) {
	var heartbeat models.Heartbeat
	q := r.db.
		Model(&models.Heartbeat{}).
		Where(&models.Heartbeat{
			UserID: user.ID,
			Origin: origin,
		}).
		Limit(1)
	q = r.queryAddTimeSorting(q, true)
	result := q.Scan(&heartbeat)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	return &heartbeat, nil
}

func (r *HeartbeatRepository) GetWithin(from, to time.Time, user *models.User) ([]*models.Heartbeat, error) {
	// https://stackoverflow.com/a/20765152/3112139
	var heartbeats []*models.Heartbeat
	if err := r.buildTimeFilteredQuery(user.ID, from.Local(), to.Local()).Find(&heartbeats).Error; err != nil {
		return nil, err
	}
	return heartbeats, nil
}

func (r *HeartbeatRepository) StreamWithin(from, to time.Time, user *models.User) (chan *models.Heartbeat, error) {
	out := make(chan *models.Heartbeat)

	rows, err := r.buildTimeFilteredQuery(user.ID, from.Local(), to.Local()).Rows()
	if err != nil {
		return nil, err
	}

	go streamRows[models.Heartbeat](rows, out, r.db, func(err error) {
		conf.Log().Error("failed to scan heartbeats row", "user", user.ID, "from", from, "to", to, "error", err)
	})
	return out, nil
}

// StreamAIActivity selects recorded code reviews and heartbeats with AI report telemetry,
// in time order. Iteration stops at the first read error, which is yielded.
func (r *HeartbeatRepository) StreamAIActivity(ctx context.Context, from, to time.Time, user *models.User) iter.Seq2[*models.Heartbeat, error] {
	query := r.buildTimeFilteredQuery(user.ID, from, to).
		Select("user_id, time, type, entity, project, category, editor, ai_model, ai_session, ai_line_changes, human_line_changes, ai_input_tokens, ai_cached_input_tokens, ai_cache_write_tokens, ai_output_tokens, a_iprompt_length, human_follow_up").
		Where("(ai_line_changes <> 0 OR human_line_changes <> 0 OR ai_input_tokens <> 0 OR ai_cached_input_tokens <> 0 OR ai_cache_write_tokens <> 0 OR ai_output_tokens <> 0 OR a_iprompt_length > 0 OR ai_session <> '' OR category = ? OR human_follow_up IS NOT NULL)", models.HeartbeatCategoryCodeReviewing)
	return scanRowsSeq[models.Heartbeat](ctx, r.db, query)
}

func (r *HeartbeatRepository) StreamWithinExcludingHeartbeats(from, to time.Time, user *models.User, exclusions []models.HeartbeatExclusionFilter) (chan *models.Heartbeat, error) {
	out := make(chan *models.Heartbeat)

	q := r.durationHeartbeatQuery(from, to, user, exclusions)
	rows, err := q.Rows()
	if err != nil {
		return nil, err
	}

	go streamRows[models.Heartbeat](rows, out, r.db, func(err error) {
		conf.Log().Error("failed to scan heartbeats row", "user", user.ID, "from", from, "to", to, "error", err)
	})
	return out, nil
}

// StreamDurationHeartbeats reads only the dimensions used by duration generation.
// Iteration stops at the first read error, which is yielded, so durations are never built from part of the range.
func (r *HeartbeatRepository) StreamDurationHeartbeats(ctx context.Context, from, to time.Time, user *models.User, exclusions []models.HeartbeatExclusionFilter) iter.Seq2[*models.Heartbeat, error] {
	query := r.durationHeartbeatQuery(from, to, user, exclusions).Select(`
		time, entity, COALESCE(type, ''), COALESCE(category, ''), COALESCE(project, ''),
		COALESCE(branch, ''), COALESCE(language, ''), COALESCE(editor, ''),
		COALESCE(ai_model, ''), COALESCE(operating_system, ''), COALESCE(machine, '')
	`)
	return scanRowsWith(ctx, query, func(rows *sql.Rows) (*models.Heartbeat, error) {
		hb := &models.Heartbeat{UserID: user.ID}
		return hb, rows.Scan(&hb.Time, &hb.Entity, &hb.Type, &hb.Category, &hb.Project,
			&hb.Branch, &hb.Language, &hb.Editor, &hb.AIModel, &hb.OperatingSystem, &hb.Machine)
	})
}

func (r *HeartbeatRepository) durationHeartbeatQuery(from, to time.Time, user *models.User, exclusions []models.HeartbeatExclusionFilter) *gorm.DB {
	q := r.buildTimeFilteredQuery(user.ID, from.Local(), to.Local())
	for _, exclusion := range exclusions {
		// only attributes which are actually set (non-zero) are included, e.g. a filter with only type set ignores category
		var conditions []string
		var args []any

		// deliberately didn't specify additional indexes for type and category, because only applied on top of user + time-filtered queries, where a "full scan" is acceptable
		// columns are nullable and `NULL != 'x'` evaluates to NULL (not true), so coalesce to empty string to not accidentally exclude rows with NULL values
		if exclusion.Type != "" {
			conditions = append(conditions, "COALESCE(type, '') != ?")
			args = append(args, exclusion.Type)
		}
		if exclusion.Category != "" {
			conditions = append(conditions, "COALESCE(category, '') != ?")
			args = append(args, exclusion.Category)
		}
		if exclusion.HasAISession {
			conditions = append(conditions, "COALESCE(ai_session, '') = ''")
		}

		if len(conditions) > 0 {
			// we use OR instead of AND here, since `NOT (type = 'app' AND category = 'ai coding')` is semantically the same as `type != 'app' OR category != 'ai coding'`
			// see https://en.wikipedia.org/wiki/De_Morgan%27s_laws#Negation_of_a_conjunction
			q = q.Where(strings.Join(conditions, " OR "), args...)
		}
	}

	return q
}

func (r *HeartbeatRepository) StreamWithinBatched(from, to time.Time, user *models.User, batchSize int) (chan []*models.Heartbeat, error) {
	out := make(chan []*models.Heartbeat)

	rows, err := r.buildTimeFilteredQuery(user.ID, from.Local(), to.Local()).Rows()
	if err != nil {
		return nil, err
	}

	go streamRowsBatched[models.Heartbeat](rows, out, r.db, batchSize, func(err error) {
		conf.Log().Error("failed to scan heartbeats row", "user", user.ID, "from", from, "to", to, "error", err)
	})
	return out, nil
}

func (r *HeartbeatRepository) StreamByUserBatched(user *models.User, batchSize int) (chan []*models.Heartbeat, error) {
	out := make(chan []*models.Heartbeat)

	q := r.db.Model(&models.Heartbeat{}).Where(&models.Heartbeat{UserID: user.ID})
	q = r.queryAddTimeSorting(q, false)
	rows, err := q.Rows()
	if err != nil {
		return nil, err
	}

	go streamRowsBatched[models.Heartbeat](rows, out, r.db, batchSize, func(err error) {
		conf.Log().Error("failed to scan heartbeats row", "user", user.ID, "error", err)
	})
	return out, nil
}

func (r *HeartbeatRepository) GetAllWithinByFilters(from, to time.Time, user *models.User, filterMap map[string][]string) ([]*models.Heartbeat, error) {
	// https://stackoverflow.com/a/20765152/3112139
	var heartbeats []*models.Heartbeat

	q := r.buildTimeFilteredQuery(user.ID, from.Local(), to.Local())
	q = filteredQuery(q, filterMap)

	if err := q.Find(&heartbeats).Error; err != nil {
		return nil, err
	}
	return heartbeats, nil
}

// aiFamilyGroup keys sums by AI model and editor, so callers can leave out other AI families than
// Claude and GPT with models.CountsAsAIUsage, as the AI report and Projects rollup do.
const aiFamilyGroup = "TRIM(COALESCE(ai_model, '')), TRIM(COALESCE(editor, ''))"

// GetAICodingStats sums AI telemetry per AI model and editor in the database and adds up the rows
// that count as AI usage. Human line changes of other AI families' heartbeats are left out with them.
func (r *HeartbeatRepository) GetAICodingStats(from, to time.Time, user *models.User, filterMap map[string][]string) (models.AICodingStats, error) {
	var groups []struct {
		AIModel string
		Editor  string
		models.AICodingStats
	}
	q := r.queryAddTimeFilterBetween(r.db.Model(&models.Heartbeat{}).Where("user_id = ?", user.ID), from, to)
	err := filteredQuery(q, filterMap).Select(`
		TRIM(COALESCE(ai_model, '')) AS ai_model,
		TRIM(COALESCE(editor, '')) AS editor,
		COALESCE(SUM(ai_line_changes), 0) AS ai_line_changes,
		COALESCE(SUM(human_line_changes), 0) AS human_line_changes,
		COUNT(CASE WHEN human_line_changes <> 0 THEN 1 END) AS human_reports,
		COALESCE(SUM(ai_input_tokens), 0) AS ai_input_tokens,
		COALESCE(SUM(ai_cached_input_tokens), 0) AS ai_cached_input_tokens,
		COALESCE(SUM(ai_cache_write_tokens), 0) AS ai_cache_write_tokens,
		COALESCE(SUM(ai_output_tokens), 0) AS ai_output_tokens
	`).Group(aiFamilyGroup).Scan(&groups).Error
	var stats models.AICodingStats
	for _, group := range groups {
		if models.CountsAsAIUsage(group.AIModel, group.Editor) {
			stats.Add(group.AICodingStats)
		}
	}
	return stats, err
}

// GetAILineChangesByModel sums line changes per AI model, leaving out heartbeats of other AI families
// than Claude and GPT, human line changes included, as GetAICodingStats does.
func (r *HeartbeatRepository) GetAILineChangesByModel(from, to time.Time, user *models.User) ([]models.AILineChangesByModel, error) {
	var groups []struct {
		Editor string
		models.AILineChangesByModel
	}
	q := r.queryAddTimeFilterBetween(r.db.Model(&models.Heartbeat{}).Where("user_id = ?", user.ID), from, to)
	err := q.Where("(ai_line_changes <> 0 OR human_line_changes <> 0)").Select(`
		TRIM(COALESCE(ai_model, '')) AS ai_model,
		TRIM(COALESCE(editor, '')) AS editor,
		COALESCE(SUM(ai_line_changes), 0) AS ai_line_changes,
		COALESCE(SUM(human_line_changes), 0) AS human_line_changes,
		COUNT(CASE WHEN ai_line_changes <> 0 THEN 1 END) AS ai_reports,
		COUNT(CASE WHEN human_line_changes <> 0 THEN 1 END) AS human_reports
	`).Group(aiFamilyGroup).Scan(&groups).Error
	if err != nil {
		return nil, err
	}
	var changes []models.AILineChangesByModel
	byModel := make(map[string]int)
	for _, group := range groups {
		if !models.CountsAsAIUsage(group.AIModel, group.Editor) {
			continue
		}
		i, ok := byModel[group.AIModel]
		if !ok {
			i = len(changes)
			byModel[group.AIModel] = i
			changes = append(changes, models.AILineChangesByModel{AIModel: group.AIModel})
		}
		changes[i].AILineChanges += group.AILineChanges
		changes[i].HumanLineChanges += group.HumanLineChanges
		changes[i].AIReports += group.AIReports
		changes[i].HumanReports += group.HumanReports
	}
	return changes, nil
}

// GetProjectAIActivity sums AI telemetry per stored project, AI session, AI model, editor and AI rate period
// in the database, so callers get a row per session rather than every heartbeat. Code reviews and human
// follow-ups keep their telemetry but are left out of sessions, as in the AI report. rateChanges, in order,
// split the rows where an AI model rate changed, so each row has one rate per model; see AIRates.Changes.
// With branches set, only heartbeats on those branches are summed; "-" selects heartbeats without a branch,
// as in summary filters.
func (r *HeartbeatRepository) GetProjectAIActivity(from, to time.Time, user *models.User, rateChanges []time.Time, branches []string) ([]models.ProjectAIActivity, error) {
	var activity []models.ProjectAIActivity
	// GROUP BY takes no bind parameters, so the constant category is inlined in both clauses.
	session := "CASE WHEN COALESCE(category, '') <> '" + models.HeartbeatCategoryCodeReviewing + "' AND human_follow_up IS NULL THEN COALESCE(ai_session, '') ELSE '' END"
	// The rate period is bound in the select list and grouped by its alias for the same reason. Only rate
	// changes within the range can split it.
	period, periodArgs := "0", []any{}
	if len(rateChanges) > 0 {
		var cases strings.Builder
		cases.WriteString("CASE")
		for i := len(rateChanges) - 1; i >= 0; i-- {
			if rateChanges[i].Before(to) {
				cases.WriteString(" WHEN time >= ? THEN " + strconv.Itoa(i+1))
				periodArgs = append(periodArgs, models.CustomTime(rateChanges[i].Local()))
			}
		}
		if len(periodArgs) > 0 {
			period = cases.String() + " ELSE 0 END"
		}
	}
	q := r.queryAddTimeFilterBetween(r.db.Model(&models.Heartbeat{}).Where("user_id = ?", user.ID), from, to)
	if len(branches) > 0 {
		q = filteredQuery(q, map[string][]string{"branch": branches})
	}
	err := q.
		Where("(ai_line_changes <> 0 OR human_line_changes <> 0 OR ai_input_tokens <> 0 OR ai_cached_input_tokens <> 0 OR ai_cache_write_tokens <> 0 OR ai_output_tokens <> 0 OR a_iprompt_length > 0 OR ai_session <> '')").
		Select(`
		COALESCE(project, '') AS project,
		`+session+` AS ai_session,
		TRIM(COALESCE(ai_model, '')) AS ai_model,
		TRIM(COALESCE(editor, '')) AS editor,
		COALESCE(SUM(ai_line_changes), 0) AS ai_line_changes,
		COALESCE(SUM(ABS(ai_line_changes)), 0) AS ai_line_churn,
		COALESCE(SUM(human_line_changes), 0) AS human_line_changes,
		COALESCE(SUM(ABS(human_line_changes)), 0) AS human_line_churn,
		COUNT(CASE WHEN human_line_changes <> 0 THEN 1 END) AS human_reports,
		COALESCE(SUM(ai_input_tokens), 0) AS ai_input_tokens,
		COALESCE(SUM(ai_cached_input_tokens), 0) AS ai_cached_input_tokens,
		COALESCE(SUM(ai_cache_write_tokens), 0) AS ai_cache_write_tokens,
		COALESCE(SUM(ai_output_tokens), 0) AS ai_output_tokens,
		COUNT(CASE WHEN a_iprompt_length > 0 THEN 1 END) AS prompts,
		COALESCE(SUM(CASE WHEN a_iprompt_length > 0 THEN a_iprompt_length ELSE 0 END), 0) AS prompt_chars,
		COALESCE(SUM(CASE WHEN ai_cached_input_tokens IS NULL THEN ai_input_tokens ELSE 0 END), 0) AS unsplit_input_tokens,
		COALESCE(SUM(CASE WHEN ai_cached_input_tokens IS NULL THEN ai_output_tokens ELSE 0 END), 0) AS unsplit_output_tokens,
		COALESCE(SUM(CASE WHEN ai_cache_write_tokens IS NULL THEN ai_input_tokens ELSE 0 END), 0) AS cache_writes_in_input_tokens,
		`+period+` AS rate_period
	`, periodArgs...).
		Group("COALESCE(project, ''), " + session + ", TRIM(COALESCE(ai_model, '')), TRIM(COALESCE(editor, '')), rate_period").
		Scan(&activity).Error
	for i := range activity {
		if period := activity[i].RatePeriod; period > 0 && period <= len(rateChanges) {
			activity[i].RatesAt = rateChanges[period-1]
		}
	}
	return activity, err
}

func (r *HeartbeatRepository) StreamWithinByFilters(from, to time.Time, user *models.User, filterMap map[string][]string) (chan *models.Heartbeat, error) {
	out := make(chan *models.Heartbeat)

	q := r.buildTimeFilteredQuery(user.ID, from.Local(), to.Local())
	q = filteredQuery(q, filterMap)

	rows, err := q.Rows()
	if err != nil {
		return nil, err
	}

	go streamRows[models.Heartbeat](rows, out, r.db, func(err error) {
		conf.Log().Error("failed to scan filtered heartbeats row", "user", user.ID, "from", from, "to", to, "error", err)
	})

	return out, nil
}

func (r *HeartbeatRepository) GetLatestByFilters(user *models.User, filterMap map[string][]string, from time.Time) (*models.Heartbeat, error) {
	var heartbeat *models.Heartbeat

	q := r.db.Model(&models.Heartbeat{}).Where(&models.Heartbeat{UserID: user.ID})
	q = r.queryAddTimeSorting(q, true)
	q = filteredQuery(q, filterMap)
	if !from.IsZero() {
		q = q.Where("time >= ?", models.CustomTime(from.Local()))
	}

	if err := q.Limit(1).Scan(&heartbeat).Error; err != nil {
		return nil, err
	}
	return heartbeat, nil
}

func (r *HeartbeatRepository) GetFirstAll() ([]*models.TimeByUser, error) {
	var result []*models.TimeByUser
	err := r.db.Raw("select user_id as user, first as time from user_heartbeats_range").Scan(&result).Error
	return result, err
}

func (r *HeartbeatRepository) GetLastAll() ([]*models.TimeByUser, error) {
	var result []*models.TimeByUser
	err := r.db.Raw("select user_id as user, last as time from user_heartbeats_range").Scan(&result).Error
	return result, err
}

func (r *HeartbeatRepository) GetRangeByUser(user *models.User) (*models.RangeByUser, error) {
	var result *models.RangeByUser
	err := r.db.Raw("select user_id as user, first, last from user_heartbeats_range where user_id = ?", user.ID).Scan(&result).Error
	return result, err
}

func (r *HeartbeatRepository) Count(approximate bool) (int64, error) {
	var count int64
	if r.config.Db.IsMySQL() && approximate {
		err := r.db.Table("information_schema.tables").
			Select("table_rows").
			Where("table_schema = ?", r.config.Db.Name).
			Where("table_name = 'heartbeats'").
			Scan(&count).Error
		if err == nil && count != 0 {
			return count, nil
		}
	}

	err := r.db.Model(&models.Heartbeat{}).Count(&count).Error
	return count, err
}

func (r *HeartbeatRepository) CountByUser(user *models.User) (int64, error) {
	var count int64
	if err := r.db.
		Model(&models.Heartbeat{}).
		Where(&models.Heartbeat{UserID: user.ID}).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func (r *HeartbeatRepository) CountByUsers(users []*models.User) ([]*models.CountByUser, error) {
	var counts []*models.CountByUser

	userIds := make([]string, len(users))
	for i, u := range users {
		userIds[i] = u.ID
	}

	if len(userIds) == 0 {
		return counts, nil
	}

	if err := r.db.
		Model(&models.Heartbeat{}).
		Select(utils.QuoteSql(r.db, "user_id as %s, count(id) as %s", "user", "count")).
		Where("user_id in ?", userIds).
		Group("user").
		Find(&counts).Error; err != nil {
		return counts, err
	}

	return counts, nil
}

func (r *HeartbeatRepository) GetEntitySetByUser(entityType uint8, userId string) ([]string, error) {
	var results []string
	if err := r.db.
		Model(&models.Heartbeat{}).
		Distinct(models.GetEntityColumn(entityType)).
		Where(&models.Heartbeat{UserID: userId}).
		Find(&results).Error; err != nil {
		return nil, err
	}
	return results, nil
}

// GetEntitiesWithoutProject returns the distinct entities of the user's heartbeats that have no project.
func (r *HeartbeatRepository) GetEntitiesWithoutProject(user *models.User) ([]string, error) {
	var results []string
	if err := r.db.
		Model(&models.Heartbeat{}).
		Distinct("entity").
		Where("user_id = ? AND (project = '' OR project IS NULL)", user.ID).
		Find(&results).Error; err != nil {
		return nil, err
	}
	return results, nil
}

// SetProjectWhereMissing sets the project of the user's heartbeats that have one of the given entities and no project yet.
// It returns the number of heartbeats updated.
func (r *HeartbeatRepository) SetProjectWhereMissing(user *models.User, entities []string, project string) (int64, error) {
	const chunkSize = 500 // stays below every dialect's bind parameter limit
	var updated int64
	for start := 0; start < len(entities); start += chunkSize {
		chunk := entities[start:min(start+chunkSize, len(entities))]
		result := r.db.
			Model(&models.Heartbeat{}).
			Where("user_id = ? AND (project = '' OR project IS NULL) AND entity IN ?", user.ID, chunk).
			Update("project", project)
		if result.Error != nil {
			return updated, result.Error
		}
		updated += result.RowsAffected
	}
	return updated, nil
}

func (r *HeartbeatRepository) DeleteBefore(t time.Time) error {
	q := r.queryAddTimeFilterLessEqual(r.db.Model(models.Heartbeat{}), t.Local())
	if err := q.Delete(models.Heartbeat{}).Error; err != nil {
		return err
	}
	return nil
}

func (r *HeartbeatRepository) DeleteByUser(user *models.User) error {
	if err := r.db.
		Where("user_id = ?", user.ID).
		Delete(models.Heartbeat{}).Error; err != nil {
		return err
	}
	return nil
}

func (r *HeartbeatRepository) DeleteByUserBefore(user *models.User, t time.Time) error {
	q := r.queryAddTimeFilterLessEqual(r.db.Model(models.Heartbeat{}), t.Local())
	if err := q.
		Where("user_id = ?", user.ID).
		Delete(models.Heartbeat{}).Error; err != nil {
		return err
	}
	return nil
}

func (r *HeartbeatRepository) GetUserProjectStats(user *models.User, from, to time.Time) ([]*models.ProjectStats, error) {
	var projectStats []*models.ProjectStats

	// note: query takes quite long, depending on the number of heartbeats (~ 7 seconds for ~ 500k heartbeats)
	// TODO: refactor this to use summaries once we implemented persisting filtered, multi-interval summaries
	// see https://github.com/muety/wakapi/issues/524#issuecomment-1731668391

	// multi-line string with backticks yields an error with the github.com/glebarez/sqlite driver

	args := []any{
		sql.Named("userid", user.ID),
		sql.Named("from", models.CustomTime(from)),
		sql.Named("to", models.CustomTime(to)),
	}

	query := "with lang_grouped as (" +
		"select project, coalesce(language, '') as language, count(*) as lang_cnt, min(time) as lang_min, max(time) as lang_max " +
		"from heartbeats " +
		"where user_id = @userid" +
		" and project != ''" +
		" and time >= @from and time < @to" +
		" group by project, coalesce(language, '')" +
		"), ranked as (" +
		"select project, language, lang_cnt, lang_min, lang_max, " +
		"sum(lang_cnt) over (partition by project) as total_cnt, " +
		"min(lang_min) over (partition by project) as overall_first, " +
		"max(lang_max) over (partition by project) as overall_last, " +
		"row_number() over (partition by project order by case when language = '' then 1 else 0 end, lang_cnt desc, language) as rn " +
		"from lang_grouped" +
		") select project, overall_first as first, overall_last as last, " +
		"total_cnt as count, language as top_language, " +
		"@userid as user_id " +
		"from ranked " +
		"where rn = 1"

	if err := r.db.
		Raw(query, args...).
		Scan(&projectStats).Error; err != nil {
		return nil, err
	}

	return projectStats, nil
}

func (r *HeartbeatRepository) GetUserAgentsByUser(user *models.User) ([]*models.UserAgent, error) {
	var results []*models.UserAgent
	if err := r.db.
		Model(&models.Heartbeat{}).
		Select("user_agent as value, operating_system as os, editor, ai_model, min(time) as first_seen, max(time) as last_seen").
		Where(&models.Heartbeat{UserID: user.ID}).
		Not("user_agent = ''").
		Group("user_agent, operating_system, editor, ai_model").
		Find(&results).Error; err != nil {
		return nil, err
	}
	return results, nil
}

func (r *HeartbeatRepository) buildTimeFilteredQuery(userId string, from, to time.Time) *gorm.DB {
	query := r.db.Model(&models.Heartbeat{}).Where(&models.Heartbeat{UserID: userId})
	query = r.queryAddTimeFilterBetween(query, from, to)
	query = r.queryAddTimeSorting(query, false)
	return query
}

func (r *HeartbeatRepository) queryAddTimeFilterBetween(q *gorm.DB, from, to time.Time) *gorm.DB {
	return q.
		Where("time >= ?", models.CustomTime(from.Local())).
		Where("time < ?", models.CustomTime(to.Local()))
}

func (r *HeartbeatRepository) queryAddTimeFilterLessEqual(q *gorm.DB, t time.Time) *gorm.DB {
	return q.Where("time <= ?", models.CustomTime(t.Local()))
}

func (r *HeartbeatRepository) queryAddTimeSorting(q *gorm.DB, desc bool) *gorm.DB {
	order := condition.Ternary(desc, "desc", "asc")
	return q.Order("time " + order)
}
