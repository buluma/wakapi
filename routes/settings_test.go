package routes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/services/imports"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
	"gorm.io/gorm"
)

type SettingsHandlerTestSuite struct {
	suite.Suite
	Cfg                    *config.Config
	Sut                    *SettingsHandler
	IsLockedMockCall       *mock.Call
	UserService            *mocks.UserServiceMock
	HeartbeatService       *mocks.HeartbeatServiceMock
	DurationService        *mocks.DurationServiceMock
	SummaryService         *mocks.SummaryServiceMock
	AliasService           *mocks.AliasServiceMock
	AggregationService     *mocks.AggregationServiceMock
	LanguageMappingService *mocks.LanguageMappingServiceMock
	ProjectLabelService    *mocks.ProjectLabelServiceMock
	ProjectRuleService     *mocks.ProjectRuleServiceMock
	KeyValueService        *mocks.KeyValueServiceMock
	MailService            *mocks.MailServiceMock
	ApiKeyService          *mocks.MockApiKeyService
	WebAuthnService        *mocks.WebAuthnServiceMock
}

func TestSettingsHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(SettingsHandlerTestSuite))
}

func (suite *SettingsHandlerTestSuite) BeforeTest(suiteName, testName string) {
	suite.Cfg = config.Empty()
	suite.Cfg.Env = "production"
	config.Set(suite.Cfg)

	suite.UserService = new(mocks.UserServiceMock)
	suite.HeartbeatService = new(mocks.HeartbeatServiceMock)
	suite.DurationService = new(mocks.DurationServiceMock)
	suite.SummaryService = new(mocks.SummaryServiceMock)
	suite.AliasService = new(mocks.AliasServiceMock)
	suite.AggregationService = new(mocks.AggregationServiceMock)
	suite.LanguageMappingService = new(mocks.LanguageMappingServiceMock)
	suite.ProjectLabelService = new(mocks.ProjectLabelServiceMock)
	suite.ProjectRuleService = new(mocks.ProjectRuleServiceMock)
	suite.KeyValueService = new(mocks.KeyValueServiceMock)
	suite.MailService = new(mocks.MailServiceMock)
	suite.ApiKeyService = new(mocks.MockApiKeyService)
	suite.WebAuthnService = new(mocks.WebAuthnServiceMock)

	suite.Sut = NewSettingsHandler(
		suite.UserService,
		suite.HeartbeatService,
		suite.DurationService,
		suite.SummaryService,
		suite.AliasService,
		suite.AggregationService,
		suite.LanguageMappingService,
		suite.ProjectLabelService,
		suite.ProjectRuleService,
		suite.KeyValueService,
		suite.MailService,
		suite.ApiKeyService,
		suite.WebAuthnService,
	)

	suite.IsLockedMockCall = suite.AggregationService.On("IsLocked", mock.Anything).Return(false).Maybe()
}

func (suite *SettingsHandlerTestSuite) TestSettingsHandler_TryLockAggregation() {
	user := "user123"

	suite.False(suite.Sut.isAggregationLocked(user))

	suite.True(suite.Sut.tryLockAggregation(user))
	suite.True(suite.Sut.isAggregationLocked(user))
	suite.False(suite.Sut.tryLockAggregation(user))

	suite.True(suite.Sut.tryLockAggregation("otherUser"))

	suite.Sut.toggleAggregationLock(user, false)
	suite.False(suite.Sut.isAggregationLocked(user))
	suite.True(suite.Sut.isAggregationLocked("otherUser"))

	suite.True(suite.Sut.tryLockAggregation(user))
}

func (suite *SettingsHandlerTestSuite) TestSettingsHandler_TryLockAggregation_ServiceLocked() {
	suite.IsLockedMockCall.Unset()
	suite.AggregationService.On("IsLocked", "serviceUser").Return(true).Maybe()
	suite.AggregationService.On("IsLocked", mock.Anything).Return(false).Maybe()

	suite.False(suite.Sut.tryLockAggregation("serviceUser"))
	suite.True(suite.Sut.isAggregationLocked("serviceUser"))

	suite.True(suite.Sut.tryLockAggregation("freeUser"))
}

func (suite *SettingsHandlerTestSuite) TestSettingsHandler_TryLockAggregation_Concurrent() {
	user := "concurrentUser"
	const goroutines = 50
	var successCount atomic.Int32
	var wg sync.WaitGroup

	wg.Add(goroutines)
	for range goroutines {
		go func() {
			defer wg.Done()
			if suite.Sut.tryLockAggregation(user) {
				successCount.Add(1)
			}
		}()
	}
	wg.Wait()

	suite.Equal(int32(1), successCount.Load())
	suite.True(suite.Sut.isAggregationLocked(user))
}

func (suite *SettingsHandlerTestSuite) TestSettingsHandler_ActionRegenerateSummaries_Conflict() {
	suite.Sut.tryLockAggregation("test_user")

	sharedData := config.NewSharedData()
	sharedData.Set(config.MiddlewareKeyPrincipal, &models.User{ID: "test_user"})
	ctx := context.WithValue(context.Background(), config.KeySharedData, sharedData)
	req := httptest.NewRequest(http.MethodPost, "/settings", nil).WithContext(ctx)
	w := httptest.NewRecorder()

	result := suite.Sut.actionRegenerateSummaries(w, req)
	suite.Equal(http.StatusConflict, result.code)
	suite.Contains(result.error, "already in progress")
}

func (suite *SettingsHandlerTestSuite) TestSettingsHandler_ActionSetWakatimeApiKey_DoesNotFollowRedirects() {
	suite.Cfg.Env = "dev" // to allow plain http and loopback addresses in ValidateWakatimeUrl
	suite.Cfg.Server.PublicNetUrl, _ = url.Parse("http://localhost:3000")

	var redirectTargetHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case config.WakatimeApiUserUrl:
			http.Redirect(w, r, "/redirected", http.StatusFound)
		case "/redirected":
			redirectTargetHits.Add(1) // must never be hit
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()

	user := &models.User{ID: "test_user"}
	result := suite.Sut.actionSetWakatimeApiKey(httptest.NewRecorder(), newWakatimeSettingsRequest(user, srv.URL))

	suite.Equal(http.StatusBadRequest, result.code)
	suite.Zero(redirectTargetHits.Load()) // the 3xx must be returned as-is, rather than being followed
	suite.Empty(result.success)
	suite.Contains(result.error, "WakaTime")
	suite.UserService.AssertNotCalled(suite.T(), "SetWakatimeApiCredentials", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *SettingsHandlerTestSuite) TestSettingsHandler_ActionSetWakatimeApiKey_AcceptsSuccessfulHealthcheck() {
	suite.Cfg.Env = "dev"
	suite.Cfg.Server.PublicNetUrl, _ = url.Parse("http://localhost:3000")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == config.WakatimeApiUserUrl {
			w.WriteHeader(http.StatusOK)
		} else {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()

	user := &models.User{ID: "test_user"}
	suite.UserService.On("SetWakatimeApiCredentials", user, "some_key", srv.URL).Return(user, nil).Once()

	result := suite.Sut.actionSetWakatimeApiKey(httptest.NewRecorder(), newWakatimeSettingsRequest(user, srv.URL))

	suite.Equal(http.StatusOK, result.code)
	suite.Empty(result.error)
	suite.UserService.AssertNumberOfCalls(suite.T(), "SetWakatimeApiCredentials", 1)
}

func newWakatimeSettingsRequest(user *models.User, apiUrl string) *http.Request {
	form := url.Values{
		"api_key": {"some_key"},
		"api_url": {apiUrl},
	}
	req := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	sharedData := config.NewSharedData()
	sharedData.Set(config.MiddlewareKeyPrincipal, user)
	return req.WithContext(context.WithValue(req.Context(), config.KeySharedData, sharedData))
}

func (suite *SettingsHandlerTestSuite) TestWakatimeImportStart() {
	user := &models.User{ID: "import-user"}
	latestTime := time.Now()
	lookupErr := errors.New("lookup failed")
	for _, tc := range []struct {
		name      string
		latest    *models.Heartbeat
		lookupErr error
		want      time.Time
	}{
		{name: "first import", want: config.BeginningOfWakatime()},
		{name: "incremental import", latest: &models.Heartbeat{Time: models.CustomTime(latestTime)}, want: latestTime},
		{name: "lookup failure", lookupErr: lookupErr},
	} {
		suite.Run(tc.name, func() {
			call := suite.HeartbeatService.On("GetLatestByOriginAndUser", imports.OriginWakatime, user).Return(tc.latest, tc.lookupErr).Once()
			defer call.Unset()
			key := "retry_" + tc.name
			suite.KeyValueService.On("GetString", key).Return((*models.KeyStringValue)(nil), gorm.ErrRecordNotFound).Once()
			if tc.lookupErr == nil {
				suite.KeyValueService.On("PutString", &models.KeyStringValue{
					Key: key, Value: tc.want.Format(time.RFC3339Nano),
				}).Return(nil).Once()
			}
			from, err := suite.Sut.beginWakatimeImport(user, key)
			suite.ErrorIs(err, tc.lookupErr)
			suite.True(from.Equal(tc.want))
		})
	}
}

func (suite *SettingsHandlerTestSuite) projectRuleRequest(userId string, form url.Values) *http.Request {
	sharedData := config.NewSharedData()
	sharedData.Set(config.MiddlewareKeyPrincipal, &models.User{ID: userId})
	ctx := context.WithValue(context.Background(), config.KeySharedData, sharedData)
	req := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(form.Encode())).WithContext(ctx)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func (suite *SettingsHandlerTestSuite) TestSettingsHandler_ActionAddProjectRule() {
	rule := &models.ProjectRule{UserID: "test_user", Pattern: `^rollcall\.opsio\.space$`, Project: "rollcall"}
	suite.ProjectRuleService.On("Create", rule).Return(rule, nil).Once()
	suite.HeartbeatService.On("ApplyProjectRules", mock.MatchedBy(func(u *models.User) bool { return u.ID == "test_user" })).Return(int64(0), nil).Once()

	req := suite.projectRuleRequest("test_user", url.Values{"pattern": {`^rollcall\.opsio\.space$`}, "project": {" rollcall "}})
	result := suite.Sut.actionAddProjectRule(httptest.NewRecorder(), req)

	suite.Equal(http.StatusOK, result.code, result.error)
	suite.Contains(result.success, "no existing heartbeats matched")
	suite.ProjectRuleService.AssertExpectations(suite.T())
	suite.HeartbeatService.AssertExpectations(suite.T())
}

func (suite *SettingsHandlerTestSuite) TestSettingsHandler_ActionAddProjectRule_Invalid() {
	req := suite.projectRuleRequest("test_user", url.Values{"pattern": {"(unclosed"}, "project": {"rollcall"}})
	result := suite.Sut.actionAddProjectRule(httptest.NewRecorder(), req)

	suite.Equal(http.StatusBadRequest, result.code)
	suite.ProjectRuleService.AssertNotCalled(suite.T(), "Create", mock.Anything)
}

func (suite *SettingsHandlerTestSuite) TestSettingsHandler_ActionDeleteProjectRule_OtherUser() {
	suite.ProjectRuleService.On("GetById", uint(7)).Return(&models.ProjectRule{ID: 7, UserID: "someone_else"}, nil).Once()

	req := suite.projectRuleRequest("test_user", url.Values{"rule_id": {"7"}})
	result := suite.Sut.actionDeleteProjectRule(httptest.NewRecorder(), req)

	suite.Equal(http.StatusForbidden, result.code)
	suite.ProjectRuleService.AssertNotCalled(suite.T(), "Delete", mock.Anything)
}
