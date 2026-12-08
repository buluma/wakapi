package view

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/muety/wakapi/models"
)

// EntityBubble is one recorded entity of a project details view, labelled for display.
type EntityBubble struct {
	Rank  int
	Label string
	// Path is the full file path, shown on demand. It is empty for hostnames.
	Path     string
	Duration time.Duration
	// Size is between 0 and 1, so that a bubble's area is proportional to its duration.
	Size float64
}

// ExactDuration shows the duration to the second, e.g. "1h 02m 03s".
func (b EntityBubble) ExactDuration() string {
	d := b.Duration.Round(time.Second)
	return fmt.Sprintf("%dh %02dm %02ds", int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60)
}

// ISODuration is the duration in ISO 8601 notation, for <time datetime="…">.
func (b EntityBubble) ISODuration() string {
	return fmt.Sprintf("PT%dS", int64(b.Duration.Round(time.Second)/time.Second))
}

var (
	windowsDrivePath = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	hostnameLabel    = regexp.MustCompile(`^(localhost|[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+)(:\d{1,5})?$`)
)

// entityLabel names an entity for display. Files are named by their base name, with the full path kept
// for a tooltip. A browser entity is only shown when it was stored as a bare hostname (e.g. "github.com").
// URLs, window titles and app names can carry private details, so they are not labelled at all.
func entityLabel(entity string) (label, path string, ok bool) {
	entity = strings.TrimSpace(entity)
	if entity == "" || strings.EqualFold(entity, models.UnknownSummaryKey) || strings.Contains(entity, "://") {
		return "", "", false
	}
	isAbsolute := strings.HasPrefix(entity, "/") || strings.HasPrefix(entity, "~/") || strings.HasPrefix(entity, `~\`) ||
		strings.HasPrefix(entity, `\\`) || windowsDrivePath.MatchString(entity)
	if !isAbsolute && strings.ContainsAny(entity, "?# \t") {
		return "", "", false // a query, fragment or spaces suggest a URL or a window title
	}
	if separator := strings.IndexAny(entity, `/\`); separator >= 0 {
		// A relative path that starts with a hostname is most likely a URL without its scheme.
		if first := entity[:separator]; !isAbsolute && strings.Index(first, ".") > 0 {
			return "", "", false
		}
		base := entity[strings.LastIndexAny(entity, `/\`)+1:]
		if base == "" {
			return "", "", false
		}
		return base, entity, true
	}
	if hostnameLabel.MatchString(entity) {
		return entity, "", true // a hostname, or a bare file name, which is shown as is either way
	}
	return "", "", false
}

// NewEntityBubbles ranks the labelled entities of a project by duration, keeping at most limit of them.
// Entities that cannot be labelled safely (see entityLabel) are left out.
func NewEntityBubbles(items []*models.SummaryItem, limit int) []EntityBubble {
	bubbles := make([]EntityBubble, 0, min(len(items), limit))
	for _, item := range items {
		duration := item.TotalFixed()
		if duration <= 0 {
			continue
		}
		if label, path, ok := entityLabel(item.Key); ok {
			bubbles = append(bubbles, EntityBubble{Label: label, Path: path, Duration: duration})
		}
	}
	slices.SortStableFunc(bubbles, func(a, b EntityBubble) int {
		return cmp.Or(cmp.Compare(b.Duration, a.Duration), cmp.Compare(a.Path+a.Label, b.Path+b.Label))
	})
	if len(bubbles) > limit {
		bubbles = bubbles[:limit]
	}
	for i := range bubbles {
		bubbles[i].Rank = i + 1
		bubbles[i].Size = math.Sqrt(float64(bubbles[i].Duration) / float64(bubbles[0].Duration))
	}
	return bubbles
}

// LabelledEntities keeps the summary's entities that entityLabel can name safely, in their order. The
// files chart draws these instead of every raw entity, so URLs and window titles stay off the page.
func (s SummaryViewModel) LabelledEntities() []*models.SummaryItem {
	entities := make([]*models.SummaryItem, 0, len(s.Entities))
	for _, item := range s.Entities {
		if _, _, ok := entityLabel(item.Key); ok {
			entities = append(entities, item)
		}
	}
	return entities
}
