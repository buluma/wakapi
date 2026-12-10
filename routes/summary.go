package routes

import (
	"fmt"
	"net/http"
	"time"

	"github.com/duke-git/lancet/v2/slice"
	"github.com/go-chi/chi/v5"
	conf "github.com/muety/wakapi/config"
	"github.com/muety/wakapi/helpers"
	"github.com/muety/wakapi/middlewares"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/models/view"
	su "github.com/muety/wakapi/routes/utils"
	"github.com/muety/wakapi/services"
	"github.com/muety/wakapi/utils"
)

const (
	dailyStatsMinRangeDays = 3
	dailyStatsMaxRangeDays = 31
	entityBubbleLimit      = 15
)

type SummaryHandler struct {
	config         *conf.Config
	userSrvc       services.IUserService
	summarySrvc    services.ISummaryService
	durationSrvc   services.IDurationService
	aliasSrvc      services.IAliasService
	heartbeatsSrvc services.IHeartbeatService
	aiReportSrvc   services.IAIReportService
	rollupSrvc     services.IProjectRollupService
}

func NewSummaryHandler(summaryService services.ISummaryService, userService services.IUserService, heartbeatsService services.IHeartbeatService, durationService services.IDurationService, aliasService services.IAliasService, aiReportService services.IAIReportService, rollupService services.IProjectRollupService) *SummaryHandler {
	return &SummaryHandler{
		summarySrvc:    summaryService,
		userSrvc:       userService,
		heartbeatsSrvc: heartbeatsService,
		durationSrvc:   durationService,
		aliasSrvc:      aliasService,
		aiReportSrvc:   aiReportService,
		rollupSrvc:     rollupService,
		config:         conf.Get(),
	}
}

func (h *SummaryHandler) RegisterRoutes(router chi.Router) {
	r := chi.NewRouter()
	auth := middlewares.NewWebAuthenticateMiddleware(h.userSrvc).
		WithRedirectTarget(defaultErrorRedirectTarget()).
		WithRedirectErrorMessage("unauthorized").Handler
	r.Use(auth)
	r.Get("/", h.GetIndex)

	router.Mount("/summary", r)
	router.With(auth).Get("/ai", h.GetAIReport)
	router.With(auth).Get("/insights", h.GetInsights)
}

func (h *SummaryHandler) GetIndex(w http.ResponseWriter, r *http.Request) {
	if h.config.IsDev() {
		loadTemplates()
	}

	q := r.URL.Query()
	if q.Get("interval") == "" && q.Get("from") == "" {
		// If the PersistentIntervalKey cookie is set, redirect to the correct summary page,
		// preserving any other query params (e.g. a project filter)
		if intervalCookie, _ := r.Cookie(models.PersistentIntervalKey); intervalCookie != nil {
			q.Set("interval", intervalCookie.Value)
			http.Redirect(w, r, fmt.Sprintf("%s/summary?%s", h.config.Server.BasePath, q.Encode()), http.StatusFound)
			return
		}

		q.Set("interval", "today")
		r.URL.RawQuery = q.Encode()
	} else if q.Get("interval") != "" {
		// Send a Set-Cookie header to persist the interval
		headerValue := fmt.Sprintf("%s=%s", models.PersistentIntervalKey, q.Get("interval"))
		w.Header().Add("Set-Cookie", headerValue)
	}

	summaryParams, _ := helpers.ParseSummaryParams(r)
	summary, err, status := su.LoadUserSummaryByParams(h.summarySrvc, summaryParams)
	if err != nil {
		conf.Log().Request(r).Error("failed to load summary", "error", err)
		w.WriteHeader(status)
		templates[conf.SummaryTemplate].Execute(w, h.buildViewModel(r, w).WithError(err.Error()))
		return
	}
	// retrieved for showing all available filters
	summaryWithoutFilter, err, status := su.LoadUserSummaryWithoutFilter(h.summarySrvc, summaryParams)
	if err != nil {
		conf.Log().Request(r).Error("failed to load summary", "error", err)
		w.WriteHeader(status)
		templates[conf.SummaryTemplate].Execute(w, h.buildViewModel(r, w).WithError(err.Error()))
		return
	}
	availableFilters := h.extractAvailableFilters(summaryWithoutFilter)

	user := middlewares.GetPrincipal(r)
	if user == nil {
		w.WriteHeader(http.StatusUnauthorized)
		templates[conf.SummaryTemplate].Execute(w, h.buildViewModel(r, w).WithError("unauthorized"))
		return
	}

	// user first data
	firstData, err := h.heartbeatsSrvc.GetFirstByUser(user)
	if err != nil {
		conf.Log().Request(r).Error("error while user's heartbeats range", "user", user.ID, "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		templates[conf.SummaryTemplate].Execute(w, h.buildViewModel(r, w).WithError(err.Error()))
		return
	}

	// timeline data (daily stats)
	var timeline []*view.TimelineViewModel
	if rangeDays := summaryParams.RangeDays(); rangeDays >= dailyStatsMinRangeDays && rangeDays <= dailyStatsMaxRangeDays {
		dailyStatsSummaries, err := h.fetchSplitSummaries(summaryParams)
		if err != nil {
			conf.Log().Request(r).Error("failed to load timeline stats", "error", err)
		} else {
			timeline = view.NewTimelineViewModel(dailyStatsSummaries)
		}
	}

	// hourly breakdown data
	var hourlyBreakdown view.HourlyBreakdownsViewModel
	var hourlyBreakdownTooMany bool
	hourlyBreakdownFrom := summaryParams.From
	if summaryParams.RangeDays() > 1 { // get at most 24 hours of hourly breakdown
		hourlyBreakdownFrom = summaryParams.To.Add(-24 * time.Hour)
	}
	if durations, err := h.durationSrvc.Get(r.Context(), hourlyBreakdownFrom, summaryParams.To, summaryParams.User, summaryParams.Filters, nil, false); err == nil {
		hourlyBreakdown = view.NewHourlyBreakdownViewModel(view.NewHourlyBreakdownItems(durations, func(t uint8, k string) string {
			s, _ := h.aliasSrvc.GetAliasOrDefault(user.ID, t, k)
			return s
		}))
		// for excessively many small segments, plotting is too performance-heavy and will freeze the browser (see https://github.com/muety/wakapi/issues/871)
		// and the chart would be unreadable anyway, so we simply disable it
		if hourlyBreakdown.NumItems() > 200 {
			hourlyBreakdown = nil
			hourlyBreakdownTooMany = true
		}
	} else {
		conf.Log().Request(r).Error("failed to load hourly breakdown stats", "error", err)
	}

	// A named project shows its rollup instead of the AI coding stats, so its figures match the projects page.
	var rollup *models.ProjectRollup
	var rollupUnavailable bool
	project := summaryParams.GetProjectFilter()
	hasRollup := project != "" && project != "-" && user.HasData
	if hasRollup {
		if rollup, err = h.rollupSrvc.GetProject(summaryParams.From, summaryParams.To, user, project, summaryParams.GetBranchFilter()); err != nil {
			conf.Log().Request(r).Error("failed to roll up project", "error", err)
			rollupUnavailable = true
		}
	}

	var aiCodingStats *models.AICodingStats
	if user.HasData && !hasRollup {
		stats, err := h.summarySrvc.GetAICodingStats(summaryParams)
		if err != nil {
			conf.Log().Request(r).Error("failed to load AI coding stats", "error", err)
		} else {
			aiCodingStats = &stats
		}
	}

	vm := view.SummaryViewModel{
		SharedLoggedInViewModel: view.SharedLoggedInViewModel{
			SharedViewModel: view.NewSharedViewModel(h.config, nil),
			User:            user,
		},
		AvailableFilters:       availableFilters,
		AICodingStats:          aiCodingStats,
		Summary:                summary,
		SummaryParams:          summaryParams,
		EditorColors:           su.FilterColors(h.config.App.GetEditorColors(), summary.Editors),
		LanguageColors:         su.FilterColors(h.config.App.GetLanguageColors(), summary.Languages),
		OSColors:               su.FilterColors(h.config.App.GetOSColors(), summary.OperatingSystems),
		RawQuery:               r.URL.RawQuery,
		UserFirstData:          firstData,
		DataRetentionMonths:    h.config.App.DataRetentionMonths,
		Timeline:               timeline,
		HourlyBreakdown:        hourlyBreakdown,
		HourlyBreakdownFrom:    hourlyBreakdownFrom,
		HourlyBreakdownTooMany: hourlyBreakdownTooMany,
	}
	now := time.Now().In(user.TZ())
	interval := q.Get("interval")
	if interval == "" {
		interval = q.Get("start")
	}
	selection := "custom"
	if helpers.MustParseInterval(interval) == models.IntervalAny {
		selection = "all"
	}
	vm.ReportLinks = dashboardReportLinks(summaryParams.From, summaryParams.To, now, firstData, selection, q.Get("project"))

	if summaryParams.IsProjectDetails() {
		vm.EntityBubbles = view.NewEntityBubbles(summary.Entities, entityBubbleLimit)
	}
	if hasRollup {
		vm.ProjectRollup, vm.ProjectRollupUnavailable = rollup, rollupUnavailable
	}

	templates[conf.SummaryTemplate].Execute(w, vm)
}

func (h *SummaryHandler) buildViewModel(r *http.Request, w http.ResponseWriter) *view.SummaryViewModel {
	user := middlewares.GetPrincipal(r)
	return su.WithSessionMessages(&view.SummaryViewModel{
		SharedLoggedInViewModel: view.SharedLoggedInViewModel{
			User:            user,
			SharedViewModel: view.NewSharedViewModel(h.config, nil),
		},
	}, r, w)
}

func (h *SummaryHandler) fetchSplitSummaries(params *models.SummaryParams) ([]*models.Summary, error) {
	summaries := make([]*models.Summary, 0)
	intervals := utils.SplitRangeByDays(params.From, params.To)
	for _, interval := range intervals {
		curSummary, err := h.summarySrvc.Aliased(interval[0], interval[1], params.User, h.summarySrvc.Retrieve, params.Filters, nil, false)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, curSummary)
	}
	return summaries, nil
}

// extractAvailableFilters extracts available filter names from a summary's various item collections.
func (h *SummaryHandler) extractAvailableFilters(summary *models.Summary) view.AvailableFilters {
	return view.AvailableFilters{
		ProjectNames:  slice.Map(summary.Projects, func(_ int, item *models.SummaryItem) string { return item.Key }),
		LanguageNames: slice.Map(summary.Languages, func(_ int, item *models.SummaryItem) string { return item.Key }),
		MachineNames:  slice.Map(summary.Machines, func(_ int, item *models.SummaryItem) string { return item.Key }),
		LabelNames:    slice.Map(summary.Labels, func(_ int, item *models.SummaryItem) string { return item.Key }),
		CategoryNames: slice.Map(summary.Categories, func(_ int, item *models.SummaryItem) string { return item.Key }),
	}
}

// dashboardReportLinks converts Dashboard timestamps to the calendar-day bounds accepted by AI and Insights.
func dashboardReportLinks(from, to, now, first time.Time, selection, project string) view.ReportLinks {
	zone := now.Location()
	window := reportWindow{
		Start: insightsMidnight(from.In(zone)),
		End:   insightsMidnight(to.In(zone).Add(-time.Nanosecond)).AddDate(0, 0, 1),
	}
	minDate, tomorrow := insightsMinDate(now, first), insightsMidnight(now).AddDate(0, 0, 1)
	if window.Start.Before(minDate) {
		window.Start = minDate
	}
	if window.End.After(tomorrow) {
		window.End = tomorrow
	}
	links := calendarReportLinks(window, selection, project)
	links.Dashboard = ""
	return links
}
