package routes

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	conf "github.com/muety/wakapi/config"
	"github.com/muety/wakapi/middlewares"
	"github.com/muety/wakapi/models/view"
	routeutils "github.com/muety/wakapi/routes/utils"
	"github.com/muety/wakapi/services"
	"github.com/muety/wakapi/utils"
)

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
	if err := templates[conf.ProjectsTemplate].Execute(w, h.buildViewModel(r, w)); err != nil {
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
	now := time.Now().In(user.TZ())
	vm := &view.ProjectsViewModel{
		SharedViewModel: view.NewSharedViewModel(h.config, nil),
		User:            user,
		PageParams:      utils.ParsePageParamsWithDefault(r, 1, 24),
		Query:           strings.TrimSpace(q.Get("q")),
		DateQuery:       make(url.Values),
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
	picker, window, err := reportDatePicker(q, "all", now, first, user.StartOfWeekDay())
	vm.DatePicker = picker
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return vm.WithError(err.Error())
	}
	var from, to time.Time
	if picker.ReportRange != "all" {
		from, to = window.Start, window.End
		vm.DateQuery.Set("range", picker.ReportRange)
		if picker.ReportRange == "custom" {
			vm.DateQuery.Set("start", picker.FromDate)
			vm.DateQuery.Set("end", picker.ToDate)
		}
		vm.SummaryFrom, vm.SummaryTo = picker.FromDate, to.Format(time.DateOnly)
	}
	projects, err := h.projectService.GetUserProjectStats(user, from, to, vm.Query, vm.PageParams, false)
	if err != nil {
		conf.Log().Request(r).Error("error while fetching project stats", "userID", user.ID, "error", err)
		w.WriteHeader(http.StatusInternalServerError)
		return vm.WithError(criticalError)
	}
	vm.Projects = projects
	if len(projects) > 0 {
		names := make([]string, len(projects))
		for i, project := range projects {
			names[i] = project.Project
		}
		// Only the projects on this page are rolled up. A failed rollup leaves the project list usable.
		if vm.Rollups, err = h.rollupService.Get(window.Start, window.End, user, names); err != nil {
			conf.Log().Request(r).Error("error while rolling up projects", "userID", user.ID, "error", err)
			vm.RollupUnavailable = true
		}
	}
	return routeutils.WithSessionMessages(vm, r, w)
}
