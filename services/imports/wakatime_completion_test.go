package imports

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/muety/artifex/v2"
	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/require"
)

func TestLegacyWakatimeImportCompletion(t *testing.T) {
	for _, tc := range []struct {
		name, rangeBody, wantError string
		startDay                   int
		queueInactive              bool
	}{
		{name: "malformed range", rangeBody: "{}", wantError: "missing WakaTime date range", startDay: 1},
		{name: "empty range", startDay: 2},
		{name: "heartbeat fetch failure", startDay: 1, wantError: "got status 500"},
		{name: "queue rejection", startDay: 1, queueInactive: true, wantError: "dispatcher is not active"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case config.WakatimeApiAllTimeUrl:
					body := tc.rangeBody
					if body == "" {
						body = `{"data":{"range":{"start_date":"2026-01-01","end_date":"2026-01-01"}}}`
					}
					fmt.Fprint(w, body)
				case config.WakatimeApiUserAgentsUrl, config.WakatimeApiMachineNamesUrl:
					fmt.Fprint(w, `{"total_pages":0,"data":[]}`)
				default:
					w.WriteHeader(http.StatusInternalServerError)
				}
			}))
			defer server.Close()
			queue := artifex.NewDispatcher(1, 0)
			if !tc.queueInactive {
				queue.Start()
				defer queue.Stop()
			}
			importer := &WakatimeHeartbeatsImporter{httpClient: server.Client(), queue: queue}
			user := &models.User{ID: "import-user", WakatimeApiUrl: server.URL}
			stream, err := importer.Import(user, time.Date(2026, 1, tc.startDay, 0, 0, 0, 0, time.UTC), time.Now())
			if tc.queueInactive {
				require.ErrorContains(t, err, tc.wantError)
				require.Nil(t, stream)
				return
			}
			require.NoError(t, err)
			err = awaitImportCompletion(t, stream)
			if tc.wantError == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantError)
			}
		})
	}
}

type wakatimeRoundTripper func(*http.Request) (*http.Response, error)

func (f wakatimeRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestWakatimeDumpImportCompletion(t *testing.T) {
	for _, tc := range []struct {
		name, pollBody, wantError string
		queueInactive             bool
	}{
		{name: "failed dump", pollBody: `{"data":[{"type":"heartbeats","has_failed":true}]}`, wantError: "heartbeat dump failed"},
		{name: "download failure", pollBody: `{"data":[{"type":"heartbeats","status":"Completed","download_url":"https://example.com/dump"}]}`, wantError: "download WakaTime dump: HTTP 502"},
		{name: "queue rejection", queueInactive: true, wantError: "dispatcher is not active"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			queue := artifex.NewDispatcher(1, 0)
			if !tc.queueInactive {
				queue.Start()
				defer queue.Stop()
			}
			client := &http.Client{Transport: wakatimeRoundTripper(func(r *http.Request) (*http.Response, error) {
				status, body := http.StatusOK, tc.pollBody
				switch {
				case r.Method == http.MethodPost:
					body = "{}"
				case r.URL.Host == "example.com":
					status, body = http.StatusBadGateway, ""
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			importer := &WakatimeDumpImporter{httpClient: client, queue: queue}
			stream, err := importer.ImportAll(&models.User{ID: "import-user"})
			if tc.queueInactive {
				require.ErrorContains(t, err, tc.wantError)
				require.Nil(t, stream)
				return
			}
			require.NoError(t, err)
			require.ErrorContains(t, awaitImportCompletion(t, stream), tc.wantError)
		})
	}
}

func awaitImportCompletion(t *testing.T, stream *WakatimeImport) error {
	t.Helper()
	timeout := time.After(3 * time.Second)
	select {
	case _, ok := <-stream.Heartbeats:
		require.False(t, ok, "expected stream to close without any heartbeats")
	case <-timeout:
		t.Fatal("heartbeat stream did not close")
	}
	select {
	case err, ok := <-stream.Done:
		require.True(t, ok, "missing completion result")
		return err
	case <-timeout:
		t.Fatal("missing completion result")
		return nil
	}
}
