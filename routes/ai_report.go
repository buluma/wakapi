package routes

import (
	"net/http"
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
	Reviews    codeReviewStats
}

func (h *SummaryHandler) GetAIReport(w http.ResponseWriter, r *http.Request) {
	if h.config.IsDev() {
		loadTemplates()
	}
	user := middlewares.GetPrincipal(r)
	vm := aiReportViewModel{
		SharedLoggedInViewModel: view.SharedLoggedInViewModel{
			SharedViewModel: view.NewSharedViewModel(h.config, nil),
			User:            user,
		},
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
	picker, window, err := reportDatePicker(q, "7", now, first, user.StartOfWeekDay())
	vm.DatePicker = picker
	if err != nil {
		vm.Error = err.Error()
		w.WriteHeader(http.StatusBadRequest)
		templates[conf.AIReportTemplate].Execute(w, vm)
		return
	}

	heartbeats, err := h.heartbeatsSrvc.StreamAIActivity(window.Start, window.End, user)
	if err != nil {
		conf.Log().Request(r).Error("failed to load AI activity", "error", err)
		vm.Error = "AI activity is temporarily unavailable."
		w.WriteHeader(http.StatusInternalServerError)
	} else {
		vm.Report = models.NewAIReport(window.Start, window.End, heartbeats)
		if len(vm.Report.ReviewHeartbeats) > 0 {
			// Generate durations before applying the category filter so adjacent coding activity
			// still bounds the time attributed to a review heartbeat.
			durations, err := h.durationSrvc.Get(window.Start, window.End, user,
				models.NewFiltersWith(models.SummaryCategory, models.HeartbeatCategoryCodeReviewing), nil, true)
			if err != nil {
				conf.Log().Request(r).Error("failed to load code review durations", "error", err)
			}
			vm.Reviews = summarizeCodeReviews(vm.Report.ReviewHeartbeats, durations, func(project string) string {
				name, err := h.aliasSrvc.GetAliasOrDefault(user.ID, models.SummaryProject, project)
				if err != nil {
					return project
				}
				return name
			})
			vm.Reviews.TimeUnavailable = err != nil
		}
	}
	templates[conf.AIReportTemplate].Execute(w, vm)
}
