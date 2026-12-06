package models

type ReviewAttribution struct {
	EligibleSessions       int
	ReviewedSessions       int
	LinkedHeartbeats       int64
	UnattributedHeartbeats int64
}

func (r ReviewAttribution) ReviewRate() float64 {
	if r.EligibleSessions == 0 {
		return 0
	}
	return float64(r.ReviewedSessions) / float64(r.EligibleSessions) * 100
}

func (r ReviewAttribution) LinkCoverage() float64 {
	total := r.LinkedHeartbeats + r.UnattributedHeartbeats
	if total == 0 {
		return 0
	}
	return float64(r.LinkedHeartbeats) / float64(total) * 100
}

type projectSession struct {
	project string
	id      string
}

func attributeReviews(sessions map[projectSession]struct{}, reviews map[projectSession]int64, total int64) ReviewAttribution {
	result := ReviewAttribution{EligibleSessions: len(sessions), UnattributedHeartbeats: total}
	for session, count := range reviews {
		if _, ok := sessions[session]; ok {
			result.ReviewedSessions++
			result.LinkedHeartbeats += count
		}
	}
	result.UnattributedHeartbeats -= result.LinkedHeartbeats
	return result
}
