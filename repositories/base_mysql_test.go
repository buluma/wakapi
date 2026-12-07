package repositories

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestOptimizeMySQLTable(t *testing.T) {
	dsn := os.Getenv("WAKAPI_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set WAKAPI_TEST_MYSQL_DSN to run against MySQL or MariaDB")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	const name = "optimize test`table"
	require.NoError(t, db.Exec("CREATE TABLE `optimize test``table` (id INT PRIMARY KEY) ENGINE=InnoDB").Error)
	t.Cleanup(func() { require.NoError(t, db.Exec("DROP TABLE `optimize test``table`").Error) })

	repo := NewBaseRepository(db)
	require.NoError(t, repo.optimizeMySQLTable(name))
	require.ErrorContains(t, repo.optimizeMySQLTable("missing_optimize_test_table"), "doesn't exist")
}
