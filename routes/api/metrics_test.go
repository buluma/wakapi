package api

import (
	"errors"
	"testing"

	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/require"
)

func TestGetAdminMetricsReturnsHeartbeatCountError(t *testing.T) {
	config.Set(config.Empty())
	users := new(mocks.UserServiceMock)
	users.On("Count").Return(1, nil)
	// Let the old implementation return a distinct error after ignoring the count failure.
	users.On("GetActive", false).Return([]*models.User(nil), errors.New("active users unavailable"))
	heartbeats := new(mocks.HeartbeatServiceMock)
	countErr := errors.New("heartbeat count unavailable")
	heartbeats.On("Count", true).Return(0, countErr)
	keyValues := new(mocks.KeyValueServiceMock)
	keyValues.On("GetString", config.KeyLatestTotalTime).Return((*models.KeyStringValue)(nil), nil)
	handler := NewMetricsHandler(users, nil, heartbeats, nil, keyValues, nil)

	metrics, err := handler.getAdminMetrics(&models.User{IsAdmin: true})
	require.ErrorIs(t, err, countErr)
	require.Nil(t, metrics)
}
