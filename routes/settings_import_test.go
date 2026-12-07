package routes

import (
	"errors"
	"testing"
	"time"

	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/services/imports"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPersistWakatimeImport(t *testing.T) {
	fetchErr := errors.New("remote fetch failed")
	insertErr := errors.New("database insert failed")
	for _, tc := range []struct {
		name                string
		fetchErr, insertErr error
		failLast            bool
		wantCount           int
	}{
		{name: "successful import", wantCount: 3},
		{name: "fetch failure", fetchErr: fetchErr, wantCount: 3},
		{name: "insert failure", insertErr: insertErr},
		{name: "partial insert failure", insertErr: insertErr, failLast: true, wantCount: 2},
		{name: "fetch and insert failures", fetchErr: fetchErr, insertErr: insertErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Empty()
			cfg.App.ImportBatchSize = 2
			heartbeatService := new(mocks.HeartbeatServiceMock)
			keyValueService := new(mocks.KeyValueServiceMock)
			handler := &SettingsHandler{config: cfg, heartbeatSrvc: heartbeatService, keyValueSrvc: keyValueService}

			first, second, third := &models.Heartbeat{ID: 1}, &models.Heartbeat{ID: 2}, &models.Heartbeat{ID: 3}
			heartbeats := make(chan *models.Heartbeat, 3)
			heartbeats <- first
			heartbeats <- second
			heartbeats <- third
			close(heartbeats)
			done := make(chan error, 1)
			done <- tc.fetchErr
			close(done)

			firstErr, lastErr := tc.insertErr, error(nil)
			if tc.failLast {
				firstErr, lastErr = nil, tc.insertErr
			}
			firstInsert := heartbeatService.On("InsertBatch", []*models.Heartbeat{first, second}).Return(firstErr).Once()
			if firstErr == nil {
				lastInsert := heartbeatService.On("InsertBatch", []*models.Heartbeat{third}).Return(lastErr).Once().NotBefore(firstInsert)
				if tc.fetchErr == nil && lastErr == nil {
					keyValueService.On("PutString", mock.MatchedBy(func(value *models.KeyStringValue) bool {
						return value.Key == "success" && value.Value != ""
					})).Return(nil).Once().NotBefore(lastInsert)
				}
			}

			count, err := handler.persistWakatimeImport(&imports.WakatimeImport{Heartbeats: heartbeats, Done: done}, "success")
			require.Equal(t, tc.wantCount, count)
			if tc.fetchErr == nil && tc.insertErr == nil {
				require.NoError(t, err)
			}
			if tc.fetchErr != nil {
				require.ErrorIs(t, err, tc.fetchErr)
			}
			if tc.insertErr != nil {
				require.ErrorIs(t, err, tc.insertErr)
			}
			heartbeatService.AssertExpectations(t)
			keyValueService.AssertExpectations(t)
		})
	}
}

func TestBeginWakatimeImportReusesSavedRange(t *testing.T) {
	heartbeats := new(mocks.HeartbeatServiceMock)
	kv := new(mocks.KeyValueServiceMock)
	handler := &SettingsHandler{heartbeatSrvc: heartbeats, keyValueSrvc: kv}
	user := &models.User{ID: "test"}
	key := "retry_test"
	start := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	checkpoint := &models.KeyStringValue{Key: key, Value: start.Format(time.RFC3339Nano)}

	kv.On("GetString", key).Return((*models.KeyStringValue)(nil), gorm.ErrRecordNotFound).Once()
	heartbeats.On("GetLatestByOriginAndUser", imports.OriginWakatime, user).Return(&models.Heartbeat{Time: models.CustomTime(start)}, nil).Once()
	kv.On("PutString", checkpoint).Return(nil).Once()
	first, err := handler.beginWakatimeImport(user, key)
	require.NoError(t, err)
	require.Equal(t, start, first)

	// A newer heartbeat may now exist, but retry must cover the full original range.
	kv.On("GetString", key).Return(checkpoint, nil).Once()
	retry, err := handler.beginWakatimeImport(user, key)
	require.NoError(t, err)
	require.Equal(t, first, retry)
	heartbeats.AssertNumberOfCalls(t, "GetLatestByOriginAndUser", 1)
	kv.AssertExpectations(t)
}
