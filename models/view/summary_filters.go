package view

import (
	"maps"
	"net/url"
	"slices"

	"github.com/muety/wakapi/models"
)

type summaryFilter struct {
	Key, Label, Value, Display, RemoveLink string
	Options                                []summaryFilterOption
}

type summaryFilterOption struct {
	Value, Label string
}

type summaryFilterForm struct {
	Fields, Active []summaryFilter
	Hidden         url.Values
	ClearLink      string
}

func (s SummaryViewModel) FilterForm() summaryFilterForm {
	query, _ := url.ParseQuery(s.RawQuery)
	hidden, clear := maps.Clone(query), maps.Clone(query)
	form := summaryFilterForm{Hidden: hidden}
	for _, field := range []struct {
		key, label string
		options    []string
		selectable bool
	}{
		{"project", "Project", s.AvailableFilters.ProjectNames, true},
		{"language", "Language", s.AvailableFilters.LanguageNames, true},
		{"machine", "Machine", s.AvailableFilters.MachineNames, true},
		{"label", "Label", s.AvailableFilters.LabelNames, true},
		{"category", "Category", s.AvailableFilters.CategoryNames, true},
		{"editor", "Editor", nil, false},
		{"operating_system", "Operating system", nil, false},
		{"entity", "Entity", nil, false},
		{"branch", "Branch", nil, false},
		{"branches", "Branches", nil, false},
	} {
		value := query.Get(field.key)
		filter := summaryFilter{Key: field.key, Label: field.label, Value: value}
		clear.Del(field.key)
		if field.selectable {
			hidden.Del(field.key)
			options := slices.Clone(field.options)
			if value == "-" {
				options = append(options, models.UnknownSummaryKey)
			} else if value != "" {
				options = append(options, value)
			}
			slices.Sort(options)
			for _, option := range slices.Compact(options) {
				if option == models.UnknownSummaryKey {
					filter.Options = append(filter.Options, summaryFilterOption{"-", "Unknown"})
					if value != option {
						continue
					}
				}
				filter.Options = append(filter.Options, summaryFilterOption{option, option})
			}
			form.Fields = append(form.Fields, filter)
		}
		if value != "" {
			filter.Display = value
			if value == "-" {
				filter.Display = "Unknown"
			}
			removed := maps.Clone(query)
			removed.Del(field.key)
			filter.RemoveLink = summaryFilterURL(removed)
			form.Active = append(form.Active, filter)
		}
	}
	form.ClearLink = summaryFilterURL(clear)
	return form
}

func summaryFilterURL(query url.Values) string {
	if encoded := query.Encode(); encoded != "" {
		return "summary?" + encoded
	}
	return "summary"
}
