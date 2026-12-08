package models

import (
	"cmp"
	"iter"
	"path"
	"slices"
	"strings"
	"time"
)

type AILineDirection struct {
	Increases int64
	Decreases int64
}

func (d *AILineDirection) add(delta int) {
	if delta < 0 {
		d.Decreases -= int64(delta)
	} else {
		d.Increases += int64(delta)
	}
}

type AIPeriodActivity struct {
	Label string
	AI    AILineDirection
	Human AILineDirection
}

type AIActivityRank struct {
	Name    string
	Project string
	Lines   int64
	AICodingStats
}

type AIReport struct {
	AICodingStats
	AI, Human         AILineDirection
	PromptCount       int64
	PromptChars       int64
	SessionCount      int
	ReviewHeartbeats  map[string]int64   `json:"-"`
	ReviewAttribution ReviewAttribution  `json:"-"`
	HumanFollowUp     HumanFollowUpStats `json:"-"`
	Monthly           bool
	Periods           []AIPeriodActivity
	Models            []AIActivityRank
	Projects          []AIActivityRank
	Files             []AIActivityRank
}

func (r AIReport) HasData() bool {
	return r.AICodingStats.HasData() || r.AI.Increases > 0 || r.AI.Decreases > 0 ||
		r.Human.Increases > 0 || r.Human.Decreases > 0 || r.PromptCount > 0 || r.SessionCount > 0
}

func (r AIReport) AveragePromptLength() int64 {
	if r.PromptCount == 0 {
		return 0
	}
	return (r.PromptChars + r.PromptCount/2) / r.PromptCount
}

// NewAIReport builds the report from heartbeats, leaving out those of other AI families than Claude
// and GPT (see CountsAsAIUsage). It returns the first read error instead of a
// report built from part of the range.
func NewAIReport(from, to time.Time, heartbeats iter.Seq2[*Heartbeat, error]) (AIReport, error) {
	report := AIReport{
		Monthly:          to.After(from.AddDate(0, 0, 45)),
		ReviewHeartbeats: make(map[string]int64),
	}
	periods := map[string]*AIPeriodActivity{}
	models := map[string]*AIActivityRank{}
	projects := map[string]*AIActivityRank{}
	type fileKey struct{ project, entity string }
	files := map[fileKey]*AIActivityRank{}
	sessions := map[string]struct{}{}
	aiProjectSessions := map[projectSession]struct{}{}
	reviewsBySession := map[projectSession]int64{}
	var reviewHeartbeats int64
	aiChanges := map[aiSessionFile]time.Time{}
	var followUps []humanFollowUpObservation

	for hb, err := range heartbeats {
		if err != nil {
			return AIReport{}, err
		}
		if !hb.CountsAsAIUsage() {
			continue
		}
		isReview := hb.Category == HeartbeatCategoryCodeReviewing
		session := projectSession{project: hb.Project, id: hb.AISession}
		// Project names and session IDs are opaque. Whitespace checks only reject blank values.
		hasProjectSession := strings.TrimSpace(session.project) != "" &&
			!hb.IsPlaceholderProject() && strings.TrimSpace(session.id) != ""
		if isReview {
			report.ReviewHeartbeats[hb.Project]++
			reviewHeartbeats++
			if hasProjectSession {
				reviewsBySession[session]++
			}
		} else if hb.Category == HeartbeatCategoryAiCoding && hasProjectSession {
			aiProjectSessions[session] = struct{}{}
		}
		if hb.hasFollowUpIdentity() {
			file := aiSessionFile{hb.UserID, hb.Project, hb.AISession, hb.Entity}
			at := hb.Time.T()
			if hb.Category == HeartbeatCategoryAiCoding && hb.AILineChanges != 0 {
				if first, exists := aiChanges[file]; !exists || at.Before(first) {
					aiChanges[file] = at
				}
			} else if hb.HumanFollowUp != nil && hb.HumanFollowUpError() == "" {
				followUps = append(followUps, humanFollowUpObservation{file, at, *hb.HumanFollowUp})
			}
		}
		report.AICodingStats.AddHeartbeat(hb)
		if hb.AIPromptLength > 0 {
			report.PromptCount++
			report.PromptChars += int64(hb.AIPromptLength)
		}
		if !isReview && hb.HumanFollowUp == nil && hb.AISession != "" {
			sessions[hb.AISession] = struct{}{}
		}
		if hb.AILineChanges != 0 || hb.HumanLineChanges != 0 {
			day := hb.Time.T().In(from.Location())
			key, label := day.Format(time.DateOnly), day.Format("Jan 2")
			if report.Monthly {
				key, label = day.Format("2006-01"), day.Format("Jan 2006")
			}
			if periods[key] == nil {
				periods[key] = &AIPeriodActivity{Label: label}
			}
			periods[key].AI.add(hb.AILineChanges)
			periods[key].Human.add(hb.HumanLineChanges)
			report.AI.add(hb.AILineChanges)
			report.Human.add(hb.HumanLineChanges)
		}

		lines := int64(hb.AILineChanges)
		if lines < 0 {
			lines = -lines
		}
		if lines != 0 || hb.AIInputTokens != 0 || hb.AICachedInputTokens != 0 || hb.AIOutputTokens != 0 {
			name := hb.AIModel
			if name == "" {
				name = "Unattributed"
			}
			if models[name] == nil {
				models[name] = &AIActivityRank{Name: name}
			}
			models[name].Lines += lines
			models[name].AICodingStats.AddHeartbeat(hb)
		}
		if lines == 0 {
			continue
		}
		if hb.Project != "" {
			if projects[hb.Project] == nil {
				projects[hb.Project] = &AIActivityRank{Name: hb.Project}
			}
			projects[hb.Project].Lines += lines
		}
		if hb.Type == HeartbeatTypeFile && hb.Entity != "" {
			key := fileKey{hb.Project, hb.Entity}
			if files[key] == nil {
				files[key] = &AIActivityRank{Name: path.Base(strings.ReplaceAll(hb.Entity, "\\", "/")), Project: hb.Project}
			}
			files[key].Lines += lines
		}
	}
	report.SessionCount = len(sessions)
	report.ReviewAttribution = attributeReviews(aiProjectSessions, reviewsBySession, reviewHeartbeats)
	report.HumanFollowUp = summarizeHumanFollowUp(aiChanges, followUps)

	if report.Monthly {
		keys := make([]string, 0, len(periods))
		for key := range periods {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			report.Periods = append(report.Periods, *periods[key])
		}
	} else {
		for day := from; day.Before(to); day = day.AddDate(0, 0, 1) {
			period := periods[day.Format(time.DateOnly)]
			if period == nil {
				period = &AIPeriodActivity{Label: day.Format("Jan 2")}
			}
			report.Periods = append(report.Periods, *period)
		}
	}
	report.Models = rankAIActivity(models, len(models))
	report.Projects = rankAIActivity(projects, 8)
	report.Files = rankAIActivity(files, 8)
	return report, nil
}

func rankAIActivity[K comparable](items map[K]*AIActivityRank, limit int) []AIActivityRank {
	ranked := make([]AIActivityRank, 0, len(items))
	for _, item := range items {
		ranked = append(ranked, *item)
	}
	slices.SortFunc(ranked, func(a, b AIActivityRank) int {
		return cmp.Or(cmp.Compare(b.Lines, a.Lines),
			cmp.Compare(b.AIInputTokens+b.AICachedInputTokens+b.AIOutputTokens, a.AIInputTokens+a.AICachedInputTokens+a.AIOutputTokens),
			cmp.Compare(a.Name, b.Name), cmp.Compare(a.Project, b.Project))
	})
	return ranked[:min(limit, len(ranked))]
}
