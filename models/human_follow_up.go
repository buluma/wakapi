package models

import (
	"strings"
	"time"
)

type HumanFollowUpStats struct {
	AIChangedFiles int
	ObservedFiles  int
	EditedFiles    int
	EditHeartbeats int
}

func (s HumanFollowUpStats) Rate() float64 {
	if s.ObservedFiles == 0 {
		return 0
	}
	return 100 * float64(s.EditedFiles) / float64(s.ObservedFiles)
}

type aiSessionFile struct {
	user, project, session, entity string
}

type humanFollowUpObservation struct {
	file   aiSessionFile
	at     time.Time
	edited bool
}

func (h *Heartbeat) hasFollowUpIdentity() bool {
	return h.Type == HeartbeatTypeFile && strings.TrimSpace(h.Entity) != "" &&
		strings.TrimSpace(h.Project) != "" && !h.IsPlaceholderProject() &&
		strings.TrimSpace(h.AISession) != ""
}

// HumanFollowUpError validates the explicit outcome before project placeholder resolution.
func (h *Heartbeat) HumanFollowUpError() string {
	switch {
	case h.HumanFollowUp == nil:
		return ""
	case h.Category != "coding":
		return "category must be coding when human_follow_up is set"
	case h.Type != HeartbeatTypeFile:
		return "type must be file when human_follow_up is set"
	case strings.TrimSpace(h.Entity) == "":
		return "entity must identify the file when human_follow_up is set"
	case strings.TrimSpace(h.Project) == "" || h.IsPlaceholderProject():
		return "project must identify the project without a placeholder when human_follow_up is set"
	case strings.TrimSpace(h.AISession) == "":
		return "ai_session is required when human_follow_up is set"
	case h.AILineChanges != 0:
		return "ai_line_changes must be zero when human_follow_up is set"
	case !*h.HumanFollowUp && h.HumanLineChanges != 0:
		return "human_line_changes must be zero when human_follow_up is false"
	default:
		return ""
	}
}

func summarizeHumanFollowUp(changes map[aiSessionFile]time.Time, observations []humanFollowUpObservation) HumanFollowUpStats {
	stats := HumanFollowUpStats{AIChangedFiles: len(changes)}
	files := make(map[aiSessionFile]bool)
	for _, observation := range observations {
		if changedAt, exists := changes[observation.file]; !exists || !observation.at.After(changedAt) {
			continue
		}
		files[observation.file] = files[observation.file] || observation.edited
		if observation.edited {
			stats.EditHeartbeats++
		}
	}
	stats.ObservedFiles = len(files)
	for _, edited := range files {
		if edited {
			stats.EditedFiles++
		}
	}
	return stats
}
