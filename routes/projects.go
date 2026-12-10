package routes

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	conf "github.com/muety/wakapi/config"
	"github.com/muety/wakapi/middlewares"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/models/view"
	routeutils "github.com/muety/wakapi/routes/utils"
	"github.com/muety/wakapi/services"
	"github.com/muety/wakapi/utils"
)

const projectsRangeSessionKey = "projects_range"

type ProjectsHandler struct {
	config           *conf.Config
	userService      services.IUserService
	heartbeatService services.IHeartbeatService
	projectService   services.IProjectService
	rollupService    services.IProjectRollupService
}

func NewProjectsHandler(userService services.IUserService, heartbeatService services.IHeartbeatService, projectService services.IProjectService, rollupService services.IProjectRollupService) *ProjectsHandler {
	return &ProjectsHandler{
		config:           conf.Get(),
		userService:      userService,
		heartbeatService: heartbeatService,
		projectService:   projectService,
		rollupService:    rollupService,
	}
}

func (h *ProjectsHandler) RegisterRoutes(router chi.Router) {
	r := chi.NewRouter()
	r.Use(
		middlewares.NewWebAuthenticateMiddleware(h.userService).
			WithRedirectTarget(defaultErrorRedirectTarget()).
			WithRedirectErrorMessage("unauthorized").Handler,
	)
	r.Get("/", h.GetIndex)

	router.Mount("/projects", r)
}

func (h *ProjectsHandler) GetIndex(w http.ResponseWriter, r *http.Request) {
	if h.config.IsDev() {
		loadTemplates()
	}
	vm := h.buildViewModel(r, w)
	if vm == nil {
		return
	}
	if err := templates[conf.ProjectsTemplate].Execute(w, vm); err != nil {
		conf.Log().Request(r).Error("failed to get projects page", "error", err)
	}
}

func (h *ProjectsHandler) buildViewModel(r *http.Request, w http.ResponseWriter) *view.ProjectsViewModel {
	user := middlewares.GetPrincipal(r)
	if user == nil { // this should actually never occur, because of auth middleware
		w.WriteHeader(http.StatusUnauthorized)
		return h.buildViewModel(r, w).WithError("unauthorized")
	}

	q := r.URL.Query()
	session, _ := conf.GetSessionStore().Get(r, conf.CookieKeySession)
	savedRange, _ := session.Values[projectsRangeSessionKey].(string)
	if q.Get("range") == "" {
		selection, _ := url.ParseQuery(savedRange)
		if selection.Get("range") == "" {
			selection.Set("range", "today")
		}
		h.redirectToRange(w, r, q, selection)
		return nil
	}

	dateQuery := url.Values{"range": {q.Get("range")}}
	if q.Get("range") == "custom" {
		dateQuery.Set("start", q.Get("start"))
		dateQuery.Set("end", q.Get("end"))
	}
	encodedRange := dateQuery.Encode()
	now := time.Now().In(user.TZ())
	vm := &view.ProjectsViewModel{
		SharedViewModel: view.NewSharedViewModel(h.config, nil),
		User:            user,
		PageParams:      utils.ParsePageParamsWithDefault(r, 1, view.DefaultProjectsPageSize),
		Query:           strings.TrimSpace(q.Get("q")),
		Sort:            q.Get("sort"),
		Compact:         q.Get("view") == "list",
	}
	// ParsePageParams reads page_size only alongside page, but search, Clear, range and date links go back to
	// the first page by leaving page out, and should keep a custom page size.
	if size, err := strconv.Atoi(q.Get("page_size")); err == nil && q.Get("page") == "" {
		vm.PageParams.PageSize = size
	}
	vm.PageParams.Page = max(1, vm.PageParams.Page)
	vm.PageParams.PageSize = max(1, vm.PageParams.PageSize)
	if vm.Sort != "time" && vm.Sort != "name" {
		vm.Sort = "recent"
	}
	retained, err := h.heartbeatService.GetRangeByUser(user)
	if err != nil {
		conf.Log().Request(r).Error("failed to load project date range", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		return vm.WithError(criticalError)
	}
	var first time.Time
	if retained != nil {
		first = retained.First.T()
	}
	picker, window, err := reportDatePicker(q, "today", now, first, user.StartOfWeekDay())
	vm.DatePicker = picker
	if err != nil {
		// A saved range can become invalid when older data is pruned.
		if encodedRange == savedRange {
			h.redirectToRange(w, r, q, url.Values{"range": {"today"}})
			return nil
		}
		w.WriteHeader(http.StatusBadRequest)
		return vm.WithError(err.Error())
	}
	vm.DateQuery = dateQuery
	// All time links to the summary with dates too: the summary page saves any interval param as the Dashboard's default range.
	vm.SummaryFrom, vm.SummaryTo = picker.FromDate, window.End.Format(time.DateOnly)
	var from, to time.Time
	if picker.ReportRange != "all" {
		from, to = window.Start, window.End
	}
	projects, err := h.projectService.GetUserProjectStats(user, from, to, vm.Query, nil, false)
	if err != nil {
		conf.Log().Request(r).Error("error while fetching project stats", "userID", user.ID, "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		return vm.WithError(criticalError)
	}
	vm.TotalProjects = len(projects)
	if len(projects) > 0 {
		// The rollup service calculates all project times in one pass. Time sorting uses those
		// same figures for ordering and display, before any projects are paginated.
		if vm.Rollups, err = h.rollupService.Get(window.Start, window.End, user, nil); err != nil {
			conf.Log().Request(r).Error("error while rolling up projects", "userID", user.ID, "error", err)
			vm.RollupUnavailable = true
		}
		projects = slices.Clone(projects)
		slices.SortFunc(projects, func(a, b *models.ProjectStats) int {
			if vm.Sort == "time" && vm.Rollups != nil {
				if order := cmp.Compare(vm.Rollup(b.Project).Time, vm.Rollup(a.Project).Time); order != 0 {
					return order
				}
			}
			if vm.Sort != "name" {
				if order := b.Last.T().Compare(a.Last.T()); order != 0 {
					return order
				}
			}
			if order := strings.Compare(strings.ToLower(a.Project), strings.ToLower(b.Project)); order != 0 {
				return order
			}
			return strings.Compare(a.Project, b.Project)
		})
		limit := vm.PageParams.Limit()
		if vm.PageParams.Page-1 <= (len(projects)-1)/limit {
			offset := vm.PageParams.Offset()
			end := offset + min(len(projects)-offset, limit)
			vm.Projects = projects[offset:end]
			vm.HasNext = end < len(projects)
		}
	}
	session.Values[projectsRangeSessionKey] = encodedRange
	return routeutils.WithSessionMessages(vm, r, w)
}

func (h *ProjectsHandler) redirectToRange(w http.ResponseWriter, r *http.Request, q, selection url.Values) {
	for _, key := range []string{"range", "start", "end"} {
		q.Del(key)
		if selection.Has(key) {
			q.Set(key, selection.Get(key))
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, h.config.Server.BasePath+"/projects?"+q.Encode(), http.StatusFound)
}
