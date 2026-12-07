package v1

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/middlewares"
	"github.com/muety/wakapi/mocks"
	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func newSummariesTestRouter(summaryService *mocks.SummaryServiceMock) *chi.Mux {
	config.Set(config.Empty())

	router := chi.NewRouter()
	apiRouter := chi.NewRouter()
	apiRouter.Use(middlewares.NewSharedDataMiddleware())
	router.Mount("/api", apiRouter)

	userService := new(mocks.UserServiceMock)
	userService.On("GetUserByKey", basicUser.ApiKey, false).Return(basicUser, nil)

	NewSummariesHandler(userService, summaryService).RegisterRoutes(apiRouter)
	return router
}

func requestSummaries(router *chi.Mux, query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/compat/wakatime/v1/users/current/summaries?"+query, nil)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", base64.StdEncoding.EncodeToString([]byte(basicUser.ApiKey))))
	router.ServeHTTP(rec, req)
	return rec
}

func TestSummariesHandler_Get_Timeout(t *testing.T) {
	summaryService := new(mocks.SummaryServiceMock)
	timeout := 15 * time.Minute
	summaryService.On("Aliased", mock.Anything, mock.Anything, basicUser, mock.Anything, mock.Anything, &timeout, mock.Anything).
		Return(&models.Summary{}, nil)
	router := newSummariesTestRouter(summaryService)

	rec := requestSummaries(router, "range=today&timeout=15")

	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	summaryService.AssertCalled(t, "Aliased", mock.Anything, mock.Anything, basicUser, mock.Anything, mock.Anything, &timeout, mock.Anything)
}

func TestSummariesHandler_Get_WithoutTimeoutUsesUserPreference(t *testing.T) {
	summaryService := new(mocks.SummaryServiceMock)
	summaryService.On("Aliased", mock.Anything, mock.Anything, basicUser, mock.Anything, mock.Anything, (*time.Duration)(nil), mock.Anything).
		Return(&models.Summary{}, nil)
	router := newSummariesTestRouter(summaryService)

	rec := requestSummaries(router, "range=today")

	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	summaryService.AssertExpectations(t)
}

func TestSummariesHandler_Get_InvalidTimeout(t *testing.T) {
	for _, timeout := range []string{"abc", "0", "61", "-5"} {
		summaryService := new(mocks.SummaryServiceMock)
		router := newSummariesTestRouter(summaryService)

		rec := requestSummaries(router, "range=today&timeout="+timeout)

		assert.Equal(t, http.StatusBadRequest, rec.Code, "timeout=%s", timeout)
		summaryService.AssertNotCalled(t, "Aliased", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	}
}
