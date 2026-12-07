package imports

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/duke-git/lancet/v2/slice"
	routeutils "github.com/muety/wakapi/routes/utils"

	"log/slog"

	"github.com/muety/artifex/v2"
	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/models"
	wakatime "github.com/muety/wakapi/models/compat/wakatime/v1"
)

// data example: https://github.com/muety/wakapi/issues/323#issuecomment-1627467052

// Large accounts can take longer to generate an export. Bound the polling job independently of download time.
const wakatimeDumpPollTimeout = 2 * time.Hour

type WakatimeDumpImporter struct {
	apiKey     string
	httpClient *http.Client
	queue      *artifex.Dispatcher
}

func NewWakatimeDumpImporter(apiKey string) *WakatimeDumpImporter {
	return &WakatimeDumpImporter{
		apiKey: apiKey,
		httpClient: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return routeutils.ValidateWakatimeUrl(req.URL.String())
		}},
		queue: config.GetQueue(config.QueueImports),
	}
}

func (w *WakatimeDumpImporter) Import(user *models.User, minFrom time.Time, maxTo time.Time) (*WakatimeImport, error) {
	slog.Info("running wakatime dump import for user", "userID", user.ID)

	url := config.WakatimeApiUrl + config.WakatimeApiDataDumpUrl // this importer only works with wakatime currently, so no point in using user's custom wakatime api url
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewBuffer([]byte(`{ "type": "heartbeats", "email_when_finished": false }`)))
	res, err := w.httpClient.Do(w.withHeaders(req))
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if res.StatusCode == http.StatusBadRequest {
		var datadumpError wakatime.DataDumpResultErrorModel
		if err := json.NewDecoder(res.Body).Decode(&datadumpError); err != nil {
			return nil, err
		}
		// A previously requested dump can still be downloaded.
		if datadumpError.Error != "Wait for your current export to expire before creating another." {
			return nil, fmt.Errorf("request WakaTime dump: HTTP %d", res.StatusCode)
		}
	} else if res.StatusCode >= 400 {
		return nil, fmt.Errorf("request WakaTime dump: HTTP %d", res.StatusCode)
	}

	out := make(chan *models.Heartbeat)
	done := make(chan error, 1)
	finish := func(err error) {
		done <- err
		close(out)
		close(done)
	}

	deadline := time.Now().Add(wakatimeDumpPollTimeout)
	var poll func()
	poll = func() {
		if time.Now().After(deadline) {
			finish(errors.New("timed out waiting for WakaTime dump"))
			return
		}

		dump, err := w.checkDumpAvailable(url)
		if err != nil {
			finish(err)
			return
		}
		if dump.Status == "Completed" {
			finish(w.downloadDump(dump.DownloadUrl, user, minFrom, maxTo, out))
			return
		}

		// Schedule only after this poll finishes so the queue never holds duplicate polls.
		time.AfterFunc(10*time.Second, func() {
			if err := w.queue.Dispatch(poll); err != nil {
				finish(fmt.Errorf("dispatch WakaTime dump poll: %w", err))
			}
		})
	}

	if err := w.queue.Dispatch(poll); err != nil {
		return nil, fmt.Errorf("dispatch WakaTime dump poll: %w", err)
	}
	return &WakatimeImport{Heartbeats: out, Done: done}, nil
}

func (w *WakatimeDumpImporter) checkDumpAvailable(url string) (*wakatime.DataDumpData, error) {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	res, err := w.httpClient.Do(w.withHeaders(req))
	if err != nil {
		return nil, fmt.Errorf("poll WakaTime dump: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return nil, fmt.Errorf("poll WakaTime dump: HTTP %d", res.StatusCode)
	}

	var data wakatime.DataDumpViewModel
	if err := json.NewDecoder(res.Body).Decode(&data); err != nil {
		return nil, fmt.Errorf("decode WakaTime dump status: %w", err)
	}
	dump, ok := slice.FindBy(data.Data, func(_ int, item *wakatime.DataDumpData) bool {
		return item != nil && item.Type == "heartbeats"
	})
	if !ok {
		return nil, errors.New("no WakaTime heartbeat dumps available")
	}
	if dump.HasFailed || dump.IsStuck || dump.Status == "Failed" {
		return nil, errors.New("WakaTime heartbeat dump failed")
	}
	return dump, nil
}

func (w *WakatimeDumpImporter) downloadDump(downloadURL string, user *models.User, minFrom, maxTo time.Time, out chan<- *models.Heartbeat) error {
	client := &http.Client{Timeout: 5 * time.Minute, Transport: w.httpClient.Transport}
	res, err := client.Get(downloadURL)
	if err != nil {
		// The signed download URL can contain credentials.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("download WakaTime dump: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return fmt.Errorf("download WakaTime dump: HTTP %d", res.StatusCode)
	}

	var data wakatime.JsonExportViewModel
	if err := json.NewDecoder(res.Body).Decode(&data); err != nil {
		return fmt.Errorf("decode WakaTime dump: %w", err)
	}

	userAgents, err := fetchUserAgents(config.WakatimeApiUrl, w.apiKey)
	if err != nil {
		return fmt.Errorf("fetch WakaTime user agents: %w", err)
	}
	machinesNames, err := fetchMachineNames(config.WakatimeApiUrl, w.apiKey)
	if err != nil {
		return fmt.Errorf("fetch WakaTime machine names: %w", err)
	}

	for _, d := range data.Days {
		if d == nil {
			return errors.New("missing day in WakaTime dump")
		}
		for _, h := range d.Heartbeats {
			if h == nil {
				return errors.New("missing heartbeat in WakaTime dump")
			}
			hb := mapHeartbeat(h, userAgents, machinesNames, user)
			if hb.Time.T().Before(minFrom) || hb.Time.T().After(maxTo) {
				continue
			}
			out <- hb
		}
	}
	return nil
}

func (w *WakatimeDumpImporter) ImportAll(user *models.User) (*WakatimeImport, error) {
	return w.Import(user, config.BeginningOfWakatime(), time.Now())
}

func (w *WakatimeDumpImporter) withHeaders(req *http.Request) *http.Request {
	req.Header.Set("Authorization", fmt.Sprintf("Basic %s", base64.StdEncoding.EncodeToString([]byte(w.apiKey))))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	// workaround for https://github.com/muety/wakapi/issues/602
	// super weird behavior:
	// when keeping req.Close set to false (keep connection alive), we'll get an "unexpected EOF" error inside checkDumpAvailable(),
	// even though i can neither reproduce this error with curl, nor in a minimal, stand-alone go example (https://go.dev/play/p/HY_RLtTWnkk works totally fine)
	// even weirder: even when creating a whole new http.Client for every request, the issue keeps occuring
	// this used to be working in the past and suddenly broke at some point (change on wakatime's end?)
	req.Close = true
	return req
}
