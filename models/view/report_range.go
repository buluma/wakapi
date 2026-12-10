package view

type ReportLinks struct {
	Dashboard string
	AI        string
	Insights  string
}

type ReportRangeOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ReportDatePicker configures the dashboard's time picker for calendar-day reports.
type ReportDatePicker struct {
	ReportRange string              `json:"reportRange"`
	FromDate    string              `json:"fromDate"`
	ToDate      string              `json:"toDate"`
	Today       string              `json:"today"`
	MinDate     string              `json:"minDate"`
	ExtraRanges []ReportRangeOption `json:"extraRanges"`
}
