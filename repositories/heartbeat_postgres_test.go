package repositories

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestResetPostgresHeartbeatSequence(t *testing.T) {
	dsn := os.Getenv("WAKAPI_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set WAKAPI_TEST_POSTGRES_DSN to run against PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	tx := db.Begin()
	require.NoError(t, tx.Error)
	t.Cleanup(func() { require.NoError(t, tx.Rollback().Error) })
	require.NoError(t, tx.Exec("SET LOCAL search_path TO pg_temp").Error)
	require.NoError(t, tx.Exec("CREATE TEMP TABLE heartbeats (id bigserial PRIMARY KEY)").Error)
	repo := &HeartbeatRepository{BaseRepository: NewBaseRepository(tx)}
	insert := func() int64 {
		var id int64
		require.NoError(t, tx.Raw("INSERT INTO heartbeats DEFAULT VALUES RETURNING id").Scan(&id).Error)
		return id
	}

	require.NoError(t, tx.Exec("INSERT INTO heartbeats (id) VALUES (3), (1000)").Error)
	require.NoError(t, repo.ResetPostgresSequence())
	require.EqualValues(t, 1001, insert())

	require.NoError(t, tx.Exec("TRUNCATE heartbeats").Error)
	require.NoError(t, repo.ResetPostgresSequence())
	require.EqualValues(t, 1, insert())

	require.NoError(t, tx.Exec("DROP TABLE heartbeats").Error)
	require.NoError(t, tx.Exec("CREATE TEMP TABLE heartbeats (id bigint PRIMARY KEY)").Error)
	require.Error(t, repo.ResetPostgresSequence())
}
