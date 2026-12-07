package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"strings"
	"time"

	"github.com/duke-git/lancet/v2/slice"
	conf "github.com/muety/wakapi/config"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const chunkSize = 1024 // 4096 worked fine for mysql, but not for sqlite

type BaseRepository struct {
	db *gorm.DB
}

func NewBaseRepository(db *gorm.DB) BaseRepository {
	return BaseRepository{db: db}
}

func (r *BaseRepository) GetDialector() string {
	return r.db.Dialector.Name()
}

func (r *BaseRepository) GetTableDDLMysql(tableName string) (result string, err error) {
	if dialector := r.GetDialector(); dialector == "mysql" {
		err = r.db.Raw("show create table ?", tableName).Scan(&result).Error
	} else {
		err = errors.New("not a mysql database")
	}
	return result, err
}

func (r *BaseRepository) GetTableDDLSqlite(tableName string) (result string, err error) {
	if dialector := r.GetDialector(); dialector == "sqlite" || dialector == "sqlite3" {
		err = r.db.Table("sqlite_master").
			Select("sql").
			Where("type = ?", "table").
			Where("name = ?", tableName).
			Take(&result).Error
	} else {
		err = errors.New("not an sqlite database")
	}
	return result, err
}

func (r *BaseRepository) RunInTx(f func(tx *gorm.DB) error) error {
	return r.db.Transaction(f)
}

func (r *BaseRepository) VacuumOrOptimize() {
	// sqlite and postgres require manual vacuuming regularly to reclaim free storage from deleted records
	// see https://www.postgresql.org/docs/current/sql-vacuum.html and https://www.sqlite.org/lang_vacuum.html
	// mysql (with innodb storage engine) runs a vacuuming-like operation automatically in the background (https://mariadb.com/docs/server/server-usage/storage-engines/innodb/innodb-purge)
	// instead, mysql optionally provides table optimization, that is, a sort of "defragmentation" (https://dev.mysql.com/doc/refman/8.4/en/optimize-table.html)
	// also see https://github.com/muety/wakapi/issues/785
	t0 := time.Now()

	if strings.HasPrefix(r.db.Dialector.Name(), "sqlite") || r.db.Dialector.Name() == "postgres" {
		if err := r.db.Exec("vacuum").Error; err != nil {
			conf.Log().Error("vacuuming failed", "error", err.Error())
			return
		}
		conf.Log().Info("vacuuming done", "time_elapsed", time.Since(t0))
		return
	}

	if r.db.Dialector.Name() == "mysql" {
		tables, err := r.db.Migrator().GetTables()
		if err != nil {
			conf.Log().Error("failed to retrieve mysql table names", "error", err.Error())
			return
		}

		failed := 0
		for _, table := range tables {
			conf.Log().Info("optimizing table", "table", table)
			if err := r.optimizeMySQLTable(table); err != nil {
				conf.Log().Error("failed to optimize table", "table", table, "error", err)
				failed++
			}
		}
		if failed > 0 {
			conf.Log().Error("table optimization finished with failures", "failed", failed, "total", len(tables), "time_elapsed", time.Since(t0))
			return
		}

		conf.Log().Info("table optimizing done", "time_elapsed", time.Since(t0))
		return
	}

	conf.Log().Info("skipping vacuuming or optimization, because running on neither sqlite, nor postgres, nor mysql")
}

func (r *BaseRepository) optimizeMySQLTable(table string) error {
	// Quote the whole name as a MySQL identifier, escaping any embedded backticks.
	identifier := "`" + strings.ReplaceAll(table, "`", "``") + "`"
	var results []struct {
		Type string `gorm:"column:Msg_type"`
		Text string `gorm:"column:Msg_text"`
	}
	if err := r.db.Raw("optimize table " + identifier).Scan(&results).Error; err != nil {
		return err
	}

	// MySQL and MariaDB can report failures in result rows even when the query succeeds.
	var ok bool
	var lastMessage string
	for _, result := range results {
		lastMessage = result.Text
		switch strings.ToLower(result.Type) {
		case "error":
			return errors.New(result.Text)
		case "status":
			ok = strings.EqualFold(result.Text, "OK") || strings.EqualFold(result.Text, "Table is already up to date")
		}
	}
	if !ok {
		return fmt.Errorf("optimization returned no successful status (last message: %q)", lastMessage)
	}
	return nil
}

func InsertBatchChunked[T any](data []T, model T, db *gorm.DB, txPerBatch bool) error {
	// insert in chunks, because otherwise sqlite (later also mysql) will complain about too many placeholders in prepared query, see https://github.com/muety/wakapi/issues/840
	chunks := slice.Chunk[T](data, chunkSize)

	if txPerBatch {
		for _, chunk := range chunks {
			if err := db.Transaction(func(tx *gorm.DB) error {
				_, err := insertBatch[T](chunk, model, tx)
				return err
			}); err != nil {
				return err
			}
		}
		return nil
	}

	return db.Transaction(func(tx *gorm.DB) error {
		for _, chunk := range chunks {
			if _, err := insertBatch[T](chunk, model, tx); err != nil {
				return err
			}
		}
		return nil
	})
}

func insertBatch[T any](data []T, model T, db *gorm.DB) (int64, error) {
	result := db.Clauses(clause.OnConflict{DoNothing: true}).Model(model).Create(&data)
	return result.RowsAffected, result.Error
}

// scanRowsSeq runs query when iterated and yields one row at a time. Unlike streamRows,
// it stops at the first scan, driver or context error and yields it, so callers can tell
// a complete result from a partial one. The rows and their connection are released when
// the caller stops early, ctx is done or the rows run out.
func scanRowsSeq[T any](ctx context.Context, db *gorm.DB, query *gorm.DB) iter.Seq2[*T, error] {
	return scanRowsWith(ctx, query, func(rows *sql.Rows) (*T, error) {
		var item T
		return &item, db.ScanRows(rows, &item)
	})
}

// scanRowsWith is scanRowsSeq with a caller-supplied scan, for queries that read selected
// columns into a model rather than scanning whole rows.
func scanRowsWith[T any](ctx context.Context, query *gorm.DB, scan func(*sql.Rows) (*T, error)) iter.Seq2[*T, error] {
	return func(yield func(*T, error) bool) {
		rows, err := query.WithContext(ctx).Rows()
		if err != nil {
			yield(nil, err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			// database/sql closes the rows asynchronously on cancellation, so check here
			// to stop at the next row rather than whenever that close lands.
			if err := ctx.Err(); err != nil {
				yield(nil, err)
				return
			}
			item, err := scan(rows)
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(item, nil) {
				return
			}
		}
		if err := rows.Err(); err != nil {
			yield(nil, err)
		}
	}
}

func streamRows[T any](rows *sql.Rows, channel chan *T, db *gorm.DB, onErr func(error)) {
	defer close(channel)
	defer rows.Close()
	for rows.Next() {
		var item T
		if err := db.ScanRows(rows, &item); err != nil {
			onErr(err)
			continue
		}
		channel <- &item
	}
}

func streamRowsBatched[T any](rows *sql.Rows, channel chan []*T, db *gorm.DB, batchSize int, onErr func(error)) {
	defer close(channel)
	defer rows.Close()

	buffer := make([]*T, 0, batchSize)

	for rows.Next() {
		var item T
		if err := db.ScanRows(rows, &item); err != nil {
			onErr(err)
			continue
		}

		buffer = append(buffer, &item)

		if len(buffer) == batchSize {
			channel <- buffer
			buffer = make([]*T, 0, batchSize)
		}
	}

	if len(buffer) > 0 {
		channel <- buffer
	}
}

func filteredQuery(q *gorm.DB, filterMap map[string][]string) *gorm.DB {
	for col, vals := range filterMap {
		q = q.Where(col+" in ?", slice.Map[string, string](vals, func(i int, val string) string {
			// query for "unknown" projects, languages, etc.
			if val == "-" {
				return ""
			}
			return val
		}))
	}
	return q
}
