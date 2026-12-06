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

// ValidHumanFollowUp checks the explicit outcome before any project placeholder is resolved.
func (h *Heartbeat) ValidHumanFollowUp() bool {
	return h.HumanFollowUp == nil || (h.hasFollowUpIdentity() && h.Category == "coding" &&
		h.AILineChanges == 0 && (*h.HumanFollowUp || h.HumanLineChanges == 0))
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
