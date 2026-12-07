package routes

import (
	"errors"
	"testing"

	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/services/imports"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestPersistWakatimeImport(t *testing.T) {
	fetchErr := errors.New("remote fetch failed")
	insertErr := errors.New("database insert failed")
	for _, tc := range []struct {
		name                string
		fetchErr, insertErr error
	}{
		{name: "successful import"},
		{name: "fetch failure", fetchErr: fetchErr},
		{name: "insert failure", insertErr: insertErr},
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

			firstInsert := heartbeatService.On("InsertBatch", []*models.Heartbeat{first, second}).Return(tc.insertErr).Once()
			if tc.insertErr == nil {
				lastInsert := heartbeatService.On("InsertBatch", []*models.Heartbeat{third}).Return(nil).Once().NotBefore(firstInsert)
				if tc.fetchErr == nil {
					keyValueService.On("PutString", mock.MatchedBy(func(value *models.KeyStringValue) bool {
						return value.Key == "success" && value.Value != ""
					})).Return(nil).Once().NotBefore(lastInsert)
				}
			}

			count, err := handler.persistWakatimeImport(&imports.WakatimeImport{Heartbeats: heartbeats, Done: done}, "success")
			require.Equal(t, 3, count)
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
