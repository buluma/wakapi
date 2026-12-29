package services

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/leandro-lugaresi/hub"
	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/repositories"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// All of these end in "_bob" or "_time", but none belongs to user "bob" or "time".
var foreignKeys = []string{
	"imprint",
	"invite_bob",
	"latest_total_time",
	"last_import_alice_bob",
	"last_successful_import_alice_bob",
	"wakatime_import_start_alice_bob",
	"sub_reminder_alice_bob",
	"sub_reminder_bob_bob",
}

func ownKeys(userId string) []string {
	return []string{
		"last_import_" + userId,
		"last_successful_import_" + userId,
		"wakatime_import_start_" + userId,
		"sub_reminder_" + userId,
	}
}

func setupUserKeyValues(t *testing.T, userId string) (*UserService, *gorm.DB) {
	cfg := config.Empty()
	cfg.Db.Dialect = config.SQLDialectSqlite
	config.Set(cfg)

	originalEventBus := config.EventBus()
	config.SetEventBus(hub.New())
	t.Cleanup(func() { config.SetEventBus(originalEventBus) })

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "wakapi_test.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.User{}, &models.KeyStringValue{}, &models.Heartbeat{}))
	require.NoError(t, db.Create(&models.User{ID: userId, ApiKey: "key-" + userId}).Error)
	for _, key := range append(ownKeys(userId), foreignKeys...) {
		require.NoError(t, db.Create(&models.KeyStringValue{Key: key, Value: "value of " + key}).Error)
	}

	keyValueService := NewKeyValueService(repositories.NewKeyValueRepository(db))
	return NewUserService(keyValueService, new(mocks.MailServiceMock), new(mocks.MockApiKeyService), repositories.NewUserRepository(db)), db
}

func keyValues(t *testing.T, db *gorm.DB) map[string]string {
	var rows []*models.KeyStringValue
	require.NoError(t, db.Find(&rows).Error)
	result := make(map[string]string, len(rows))
	for _, row := range rows {
		result[row.Key] = row.Value
	}
	return result
}

func TestUserService_Delete_OnlyRemovesOwnKeyValues(t *testing.T) {
	for _, userId := range []string{"bob", "time"} {
		t.Run(userId, func(t *testing.T) {
			sut, db := setupUserKeyValues(t, userId)
			require.NoError(t, sut.Delete(&models.User{ID: userId}))

			expected := map[string]string{}
			for _, key := range foreignKeys {
				expected[key] = "value of " + key
			}
			assert.Equal(t, expected, keyValues(t, db))
		})
	}
}

func TestUserService_ChangeUserId_OnlyRenamesOwnKeyValues(t *testing.T) {
	for _, userId := range []string{"bob", "time"} {
		t.Run(userId, func(t *testing.T) {
			sut, db := setupUserKeyValues(t, userId)
			_, err := sut.ChangeUserId(&models.User{ID: userId}, "carol")
			require.NoError(t, err)

			expected := map[string]string{}
			for _, key := range foreignKeys {
				expected[key] = "value of " + key
			}
			for i, key := range ownKeys("carol") {
				expected[key] = "value of " + ownKeys(userId)[i]
			}
			assert.Equal(t, expected, keyValues(t, db))
		})
	}
}
