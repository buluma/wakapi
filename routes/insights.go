package routes

import (
	"net/http"
	"time"

	conf "github.com/muety/wakapi/config"
	"github.com/muety/wakapi/middlewares"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/models/view"
)

type insightsViewModel struct {
	view.SharedLoggedInViewModel
	DatePicker           view.ReportDatePicker
	Start, Through, Zone string
	First, Last          time.Time
	Report               insightsReport
}

func (h *SummaryHandler) GetInsights(w http.ResponseWriter, r *http.Request) {
	if h.config.IsDev() {
		loadTemplates()
	}
	user := middlewares.GetPrincipal(r)
	q := r.URL.Query()
	now := time.Now().In(user.TZ())
	vm := insightsViewModel{
		SharedViewModel: view.NewSharedViewModel(h.config, nil),
		User:            user,
		Zone:            now.Location().String() + " · " + now.Format("MST (UTC-07:00)"),
	}

	retained, err := h.heartbeatsSrvc.GetRangeByUser(user)
	if err != nil {
		h.renderInsightsError(w, r, vm, err)
		return
	}
	if retained != nil {
		vm.First, vm.Last = retained.First.T().In(now.Location()), retained.Last.T().In(now.Location())
	}
	picker, window, err := reportDatePicker(q, "7", now, vm.First, user.StartOfWeekDay())
	vm.DatePicker = picker
	if err != nil {
		vm.Start, vm.Through = q.Get("start"), q.Get("end")
		vm.Error = err.Error()
		w.WriteHeader(http.StatusBadRequest)
		templates[conf.InsightsTemplate].Execute(w, vm)
		return
	}

	vm.Start = window.Start.Format(time.DateOnly)
	vm.Through = window.End.AddDate(0, 0, -1).Format(time.DateOnly)
	vm.ReportLinks = calendarReportLinks(window, r.URL.Query().Get("range"), "")
	if !vm.First.IsZero() && vm.First.Before(window.End) && !vm.Last.Before(window.Start) {
		// Bound storage reads to actual history while leaving the calendar's selected dates intact.
		from := window.Start
		if vm.First.After(from) {
			from = insightsMidnight(vm.First)
		}
		if err := h.loadInsightsActivity(&vm.Report, user, from, window.End, r); err != nil {
			h.renderInsightsError(w, r, vm, err)
			return
		}
	}
	vm.Report.buildCalendar(window.Start, window.End)
	templates[conf.InsightsTemplate].Execute(w, vm)
}

func (h *SummaryHandler) renderInsightsError(w http.ResponseWriter, r *http.Request, vm insightsViewModel, err error) {
	conf.Log().Request(r).Error("failed to load insights", "error", err)
	vm.Error = "Insights are temporarily unavailable."
	w.WriteHeader(http.StatusInternalServerError)
	templates[conf.InsightsTemplate].Execute(w, vm)
}

func (h *SummaryHandler) loadInsightsActivity(report *insightsReport, user *models.User, from, to time.Time, r *http.Request) error {
	// Recompute from retained heartbeats so gaps in the persisted duration cache cannot hide older activity.
	durations, err := h.durationSrvc.Get(r.Context(), from, to, user, nil, nil, true)
	if err != nil {
		return err
	}
	report.addDurations(durations, from.Location(), func(kind uint8, name string) string {
		alias, err := h.aliasSrvc.GetAliasOrDefault(user.ID, kind, name)
		if err != nil {
			conf.Log().Request(r).Warn("failed to resolve insights alias", "error", err)
			return name
		}
		return alias
	})

	changes, err := h.heartbeatsSrvc.GetAILineChangesByModel(from, to, user)
	if err != nil {
		return err
	}
	for _, modelChanges := range changes {
		report.addLineChanges(modelChanges)
	}
	return nil
}
