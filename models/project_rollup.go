package models

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/duke-git/lancet/v2/formatter"
)

// ProjectAIActivity is the AI telemetry of one stored project and AI session. AISession is empty for
// heartbeats outside a session, including code reviews and human follow-ups, which the AI report does
// not count as sessions either.
type ProjectAIActivity struct {
	Project   string
	AISession string
	// AIModel and Editor identify the AI family, see CountsAsAIUsage.
	AIModel string
	Editor  string
	AICodingStats
	// Churn sums absolute line changes, so edits that cancel out still count as recorded changes.
	AILineChurn    int64
	HumanLineChurn int64
	Prompts        int64
	PromptChars    int64
}

// AISessionUsage is what one AI session recorded within a project.
type AISessionUsage struct {
	Prompts     int64
	PromptChars int64
	Tokens      int64
}

// Metric is a derived figure that is only Valid when its denominator was recorded.
type Metric struct {
	Value float64
	Valid bool
}

// String shows the figure with up to one decimal, whole numbers from 100 with thousands separators,
// or a dash when it was not recorded.
func (m Metric) String() string {
	if !m.Valid {
		return "–"
	}
	if math.Abs(m.Value) >= 100 {
		return formatter.Comma(int64(math.Round(m.Value)), "")
	}
	return strings.TrimSuffix(strconv.FormatFloat(m.Value, 'f', 1, 64), ".0")
}

// Percent rounds the figure to a whole percentage.
func (m Metric) Percent() string {
	return strconv.Itoa(int(math.Round(m.Value))) + "%"
}

func ratio(numerator, denominator float64) Metric {
	if denominator == 0 {
		return Metric{}
	}
	return Metric{numerator / denominator, true}
}

// ProjectRollup combines a project's time with its AI and human telemetry for a date range.
type ProjectRollup struct {
	Project string
	// Time comes from durations, which include agent activity.
	Time time.Duration
	AICodingStats
	AILineChurn    int64
	HumanLineChurn int64
	Prompts        int64
	PromptChars    int64
	Sessions       map[string]AISessionUsage
}

func (r *ProjectRollup) add(activity ProjectAIActivity) {
	r.AILineChanges += activity.AILineChanges
	r.HumanLineChanges += activity.HumanLineChanges
	r.HumanReports += activity.HumanReports
	r.AIInputTokens += activity.AIInputTokens
	r.AICachedInputTokens += activity.AICachedInputTokens
	r.AIOutputTokens += activity.AIOutputTokens
	r.AILineChurn += activity.AILineChurn
	r.HumanLineChurn += activity.HumanLineChurn
	r.Prompts += activity.Prompts
	r.PromptChars += activity.PromptChars
	if activity.AISession == "" {
		return
	}
	if r.Sessions == nil {
		r.Sessions = make(map[string]AISessionUsage)
	}
	session := r.Sessions[activity.AISession]
	session.Prompts += activity.Prompts
	session.PromptChars += activity.PromptChars
	session.Tokens += activity.AIInputTokens + activity.AICachedInputTokens + activity.AIOutputTokens
	r.Sessions[activity.AISession] = session
}

func (r ProjectRollup) TotalTokens() int64 {
	return r.AIInputTokens + r.AICachedInputTokens + r.AIOutputTokens
}

func (r ProjectRollup) SessionCount() int {
	return len(r.Sessions)
}

func (r ProjectRollup) HasAIActivity() bool {
	return r.AILineChanges != 0 || r.AILineChurn != 0 || r.TotalTokens() != 0 || r.Prompts != 0 || len(r.Sessions) != 0
}

// AIShare is the AI percentage of recorded line changes. It is not ok without human line change
// telemetry, because a missing human figure would make any AI share look like 100%.
func (r ProjectRollup) AIShare() (float64, bool) {
	if !r.HasHumanLineChanges() || r.AILineChurn+r.HumanLineChurn == 0 {
		return 0, false
	}
	return 100 * float64(r.AILineChurn) / float64(r.AILineChurn+r.HumanLineChurn), true
}

// AIShareMetric wraps AIShare for templates.
func (r ProjectRollup) AIShareMetric() Metric {
	share, ok := r.AIShare()
	return Metric{share, ok}
}

func (r ProjectRollup) sessionTotals() (prompts, tokens int64) {
	for _, session := range r.Sessions {
		prompts += session.Prompts
		tokens += session.Tokens
	}
	return prompts, tokens
}

func (r ProjectRollup) AveragePromptsPerSession() Metric {
	prompts, _ := r.sessionTotals()
	return ratio(float64(prompts), float64(len(r.Sessions)))
}

func (r ProjectRollup) MedianPromptsPerSession() Metric {
	if len(r.Sessions) == 0 {
		return Metric{}
	}
	counts := make([]int64, 0, len(r.Sessions))
	for _, session := range r.Sessions {
		counts = append(counts, session.Prompts)
	}
	slices.Sort(counts)
	middle := len(counts) / 2
	if len(counts)%2 == 1 {
		return Metric{float64(counts[middle]), true}
	}
	return Metric{float64(counts[middle-1]+counts[middle]) / 2, true}
}

func (r ProjectRollup) AveragePromptLength() Metric {
	return ratio(float64(r.PromptChars), float64(r.Prompts))
}

// AveragePromptLengthPerSession averages each session's mean prompt length, so long sessions do
// not outweigh short ones. Sessions without prompts are left out.
func (r ProjectRollup) AveragePromptLengthPerSession() Metric {
	var sum float64
	var sessions int
	for _, session := range r.Sessions {
		if session.Prompts > 0 {
			sum += float64(session.PromptChars) / float64(session.Prompts)
			sessions++
		}
	}
	return ratio(sum, float64(sessions))
}

func (r ProjectRollup) TokensPerPrompt() Metric {
	return ratio(float64(r.TotalTokens()), float64(r.Prompts))
}

func (r ProjectRollup) TokensPerSession() Metric {
	_, tokens := r.sessionTotals()
	return ratio(float64(tokens), float64(len(r.Sessions)))
}

// ProjectRollups holds one rollup per aliased project. AI activity without a project is kept in
// Unattributed instead of being dropped.
type ProjectRollups struct {
	Projects     map[string]*ProjectRollup
	Unattributed ProjectRollup
}

func (r *ProjectRollups) Get(project string) *ProjectRollup {
	if r == nil {
		return nil
	}
	return r.Projects[project]
}

func isUnattributedProject(project string) bool {
	hb := Heartbeat{Project: project}
	return strings.TrimSpace(project) == "" || hb.IsPlaceholderProject()
}

// NewProjectRollups merges project durations, keyed by aliased project, with AI activity, keyed by
// stored project, which alias maps to its aliased name. Activity of other AI families than Claude and
// GPT is left out, as in the AI report; its time stays in the durations.
func NewProjectRollups(times map[string]time.Duration, activity []ProjectAIActivity, alias func(string) string) *ProjectRollups {
	rollups := &ProjectRollups{
		Projects: make(map[string]*ProjectRollup, len(times)),
	}
	project := func(name string) *ProjectRollup {
		if rollups.Projects[name] == nil {
			rollups.Projects[name] = &ProjectRollup{Project: name}
		}
		return rollups.Projects[name]
	}
	for name, duration := range times {
		project(name).Time += duration
	}
	for _, row := range activity {
		if !CountsAsAIUsage(row.AIModel, row.Editor) {
			continue
		}
		if isUnattributedProject(row.Project) {
			rollups.Unattributed.add(row)
			continue
		}
		project(alias(row.Project)).add(row)
	}
	return rollups
}
