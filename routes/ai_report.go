package routes

import (
	"maps"
	"net/http"
	"strings"
	"time"

	conf "github.com/muety/wakapi/config"
	"github.com/muety/wakapi/middlewares"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/models/view"
)

type aiReportViewModel struct {
	view.SharedLoggedInViewModel
	DatePicker view.ReportDatePicker
	Report     models.AIReport
	Reviews    models.CodeReviewStats
	// Project limits the report to one aliased project, ClearProjectLink drops that filter again.
	Project          string
	ClearProjectLink string
}

func (h *SummaryHandler) GetAIReport(w http.ResponseWriter, r *http.Request) {
	if h.config.IsDev() {
		loadTemplates()
	}
	user := middlewares.GetPrincipal(r)
	vm := aiReportViewModel{
		SharedViewModel: view.NewSharedViewModel(h.config, nil),
		User:            user,
	}
	now := time.Now().In(user.TZ())
	q := r.URL.Query()
	if q.Get("range") == "" && (q.Get("start") != "" || q.Get("end") != "") {
		q.Set("range", "custom")
		if q.Get("end") == "" {
			q.Set("end", now.Format(time.DateOnly))
		}
		if q.Get("start") == "" {
			if end, err := time.ParseInLocation(time.DateOnly, q.Get("end"), now.Location()); err == nil {
				q.Set("start", end.AddDate(0, 0, -6).Format(time.DateOnly))
			}
		}
	}
	retained, err := h.heartbeatsSrvc.GetRangeByUser(user)
	if err != nil {
		conf.Log().Request(r).Error("failed to load AI date range", "error", err)
		vm.Error = "AI activity is temporarily unavailable."
		w.WriteHeader(http.StatusInternalServerError)
		templates[conf.AIReportTemplate].Execute(w, vm)
		return
	}
	var first time.Time
	if retained != nil {
		first = retained.First.T()
	}
	if vm.Project = strings.TrimSpace(q.Get("project")); vm.Project != "" {
		all := maps.Clone(q)
		all.Del("project")
		vm.ClearProjectLink = "ai?" + all.Encode()
	}
	picker, window, err := reportDatePicker(q, "7", now, first, user.StartOfWeekDay())
	vm.DatePicker = picker
	if err != nil {
		vm.Error = err.Error()
		w.WriteHeader(http.StatusBadRequest)
		templates[conf.AIReportTemplate].Execute(w, vm)
		return
	}
	vm.ReportLinks = calendarReportLinks(window, r.URL.Query().Get("range"), vm.Project)

	report, reviews, err := h.aiReportSrvc.Get(r.Context(), window.Start, window.End, user, vm.Project)
	if err != nil {
		conf.Log().Request(r).Error("failed to load AI activity", "error", err)
		vm.Error = "AI activity is temporarily unavailable."
		w.WriteHeader(http.StatusInternalServerError)
	} else {
		vm.Report, vm.Reviews = report, reviews
	}
	templates[conf.AIReportTemplate].Execute(w, vm)
}
