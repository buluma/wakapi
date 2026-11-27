package mocks

import (
	"context"
	"iter"
	"time"

	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/utils"
	"github.com/stretchr/testify/mock"
)

type HeartbeatServiceMock struct {
	mock.Mock
}

func (m *HeartbeatServiceMock) GetAILineChangesByModel(from, to time.Time, user *models.User) ([]models.AILineChangesByModel, error) {
	args := m.Called(from, to, user)
	changes, _ := args.Get(0).([]models.AILineChangesByModel)
	return changes, args.Error(1)
}

func (m *HeartbeatServiceMock) GetProjectAIActivity(from, to time.Time, user *models.User, rateChanges []time.Time, branches []string) ([]models.ProjectAIActivity, error) {
	args := m.Called(from, to, user, rateChanges, branches)
	activity, _ := args.Get(0).([]models.ProjectAIActivity)
	return activity, args.Error(1)
}

func (m *HeartbeatServiceMock) GetAICodingStats(from, to time.Time, user *models.User, filters *models.Filters) (models.AICodingStats, error) {
	args := m.Called(from, to, user, filters)
	return args.Get(0).(models.AICodingStats), args.Error(1)
}

func (m *HeartbeatServiceMock) Insert(h *models.Heartbeat) error {
	args := m.Called(h)
	return args.Error(0)
}

func (m *HeartbeatServiceMock) InsertBatch(h []*models.Heartbeat) error {
	args := m.Called(h)
	return args.Error(0)
}

func (m *HeartbeatServiceMock) ApplyProjectRules(user *models.User) (int64, error) {
	args := m.Called(user)
	return args.Get(0).(int64), args.Error(1)
}

func (m *HeartbeatServiceMock) Count(a bool) (int64, error) {
	args := m.Called(a)
	return int64(args.Int(0)), args.Error(1)
}

func (m *HeartbeatServiceMock) CountByUser(user *models.User) (int64, error) {
	args := m.Called(user)
	return args.Get(0).(int64), args.Error(0)
}

func (m *HeartbeatServiceMock) CountByUsers(users []*models.User) ([]*models.CountByUser, error) {
	args := m.Called(users)
	return args.Get(0).([]*models.CountByUser), args.Error(0)
}

func (m *HeartbeatServiceMock) GetAllWithin(time time.Time, time2 time.Time, user *models.User) ([]*models.Heartbeat, error) {
	args := m.Called(time, time2, user)
	return args.Get(0).([]*models.Heartbeat), args.Error(1)
}

func (m *HeartbeatServiceMock) StreamAIActivity(ctx context.Context, from, to time.Time, user *models.User) iter.Seq2[*models.Heartbeat, error] {
	args := m.Called(ctx, from, to, user)
	return args.Get(0).(iter.Seq2[*models.Heartbeat, error])
}

func (m *HeartbeatServiceMock) StreamAllWithin(t time.Time, t2 time.Time, u *models.User) (chan *models.Heartbeat, error) {
	args := m.Called(t, t2, u)
	return args.Get(0).(chan *models.Heartbeat), args.Error(1)
}

func (m *HeartbeatServiceMock) StreamAllWithinRaw(t time.Time, t2 time.Time, u *models.User) (chan *models.Heartbeat, error) {
	args := m.Called(t, t2, u)
	return args.Get(0).(chan *models.Heartbeat), args.Error(1)
}

func (m *HeartbeatServiceMock) StreamAllWithinExcludingHeartbeats(ctx context.Context, t time.Time, t2 time.Time, u *models.User, exclusions []models.HeartbeatExclusionFilter) iter.Seq2[*models.Heartbeat, error] {
	args := m.Called(ctx, t, t2, u, exclusions)
	return args.Get(0).(iter.Seq2[*models.Heartbeat, error])
}

func (m *HeartbeatServiceMock) GetAllWithinByFilters(time time.Time, time2 time.Time, user *models.User, filters *models.Filters) ([]*models.Heartbeat, error) {
	args := m.Called(time, time2, user, filters)
	return args.Get(0).([]*models.Heartbeat), args.Error(1)
}

func (m *HeartbeatServiceMock) StreamAllWithinByFilters(t time.Time, t2 time.Time, user *models.User, filters *models.Filters) (chan *models.Heartbeat, error) {
	args := m.Called(t, t2, user, filters)
	return args.Get(0).(chan *models.Heartbeat), args.Error(1)
}

func (m *HeartbeatServiceMock) GetFirstAll() ([]*models.TimeByUser, error) {
	args := m.Called()
	return args.Get(0).([]*models.TimeByUser), args.Error(1)
}

func (m *HeartbeatServiceMock) GetLastAll() ([]*models.TimeByUser, error) {
	args := m.Called()
	return args.Get(0).([]*models.TimeByUser), args.Error(1)
}

func (m *HeartbeatServiceMock) GetFirstByUser(u *models.User) (time.Time, error) {
	args := m.Called(u)
	return args.Get(0).(time.Time), args.Error(1)
}

func (m *HeartbeatServiceMock) GetLastByUser(u *models.User) (time.Time, error) {
	args := m.Called(u)
	return args.Get(0).(time.Time), args.Error(1)
}

func (m *HeartbeatServiceMock) GetRangeByUser(u *models.User) (*models.RangeByUser, error) {
	args := m.Called(u)
	return args.Get(0).(*models.RangeByUser), args.Error(1)
}

func (m *HeartbeatServiceMock) GetLatestByUser(user *models.User, skipCache bool) (*models.Heartbeat, error) {
	args := m.Called(user, skipCache)
	return args.Get(0).(*models.Heartbeat), args.Error(1)
}

func (m *HeartbeatServiceMock) GetLatestByOriginAndUser(s string, user *models.User) (*models.Heartbeat, error) {
	args := m.Called(s, user)
	return args.Get(0).(*models.Heartbeat), args.Error(1)
}

func (m *HeartbeatServiceMock) GetLatestByFilters(u *models.User, f *models.Filters, skipCache bool, from time.Time) (*models.Heartbeat, error) {
	args := m.Called(u, f, skipCache, from)
	return args.Get(0).(*models.Heartbeat), args.Error(1)
}

func (m *HeartbeatServiceMock) GetEntitySetByUser(u uint8, user string) ([]string, error) {
	args := m.Called(u, user)
	return args.Get(0).([]string), args.Error(1)
}

func (m *HeartbeatServiceMock) DeleteBefore(time time.Time) error {
	args := m.Called(time)
	return args.Error(0)
}

func (m *HeartbeatServiceMock) DeleteByUser(u *models.User) error {
	args := m.Called(u)
	return args.Error(0)
}

func (m *HeartbeatServiceMock) DeleteByUserBefore(u *models.User, t time.Time) error {
	args := m.Called(u, t)
	return args.Error(0)
}

func (m *HeartbeatServiceMock) GetUserProjectStats(u *models.User, t, t2 time.Time, s string, p *utils.PageParams, b bool) ([]*models.ProjectStats, error) {
	args := m.Called(u, t, t2, s, p, b)
	return args.Get(0).([]*models.ProjectStats), args.Error(1)
}

func (m *HeartbeatServiceMock) GetUserAgentsByUser(u *models.User) ([]*models.UserAgent, error) {
	args := m.Called(u)
	return args.Get(0).([]*models.UserAgent), args.Error(0)
}
