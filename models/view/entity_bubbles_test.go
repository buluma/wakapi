package view

import (
	"testing"
	"time"

	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func entityItems(totals map[string]time.Duration) []*models.SummaryItem {
	items := make([]*models.SummaryItem, 0, len(totals))
	for key, total := range totals {
		// Summary items hold seconds in a time.Duration.
		items = append(items, &models.SummaryItem{Type: models.SummaryEntity, Key: key, Total: total / time.Second})
	}
	return items
}

func TestNewEntityBubbles_LabelsFilesAndHostnamesOnly(t *testing.T) {
	bubbles := NewEntityBubbles(entityItems(map[string]time.Duration{
		"/home/me/wakapi/routes/summary.go":        4 * time.Hour,
		`C:\code\wakapi\main.go`:                   time.Hour,
		"~/notes/todo.md":                          30 * time.Minute,
		"routes/projects.go":                       20 * time.Minute,
		"github.com":                               15 * time.Minute,
		"localhost:3000":                           10 * time.Minute,
		"https://github.com/buluma/wakapi/pull/40": 3 * time.Hour,
		"github.com/buluma/wakapi?tab=readme":      2 * time.Hour,
		"Inbox (3) - someone@example.com - Mail":   2 * time.Hour,
		"Claude Code":                              time.Hour,
		"unknown":                                  time.Hour,
		"":                                         time.Hour,
		"/home/me/wakapi/routes/empty.go":          0,
	}), 20)

	labels := make([]string, len(bubbles))
	for i, b := range bubbles {
		labels[i] = b.Label
	}
	assert.Equal(t, []string{"summary.go", "main.go", "todo.md", "projects.go", "github.com", "localhost:3000"}, labels,
		"URLs, window titles, app names, unknown and empty entities are left out, the rest is ranked by duration")

	assert.Equal(t, "/home/me/wakapi/routes/summary.go", bubbles[0].Path)
	assert.Equal(t, `C:\code\wakapi\main.go`, bubbles[1].Path)
	assert.Equal(t, "routes/projects.go", bubbles[3].Path)
	assert.Empty(t, bubbles[4].Path, "a hostname has no path to show")
	for i, b := range bubbles {
		assert.Equal(t, i+1, b.Rank)
	}
}

func TestNewEntityBubbles_SizesAndLimit(t *testing.T) {
	bubbles := NewEntityBubbles(entityItems(map[string]time.Duration{
		"/a.go": 4 * time.Hour,
		"/b.go": time.Hour,
		"/c.go": time.Hour + 2*time.Minute + 3*time.Second,
	}), 2)

	require.Len(t, bubbles, 2)
	assert.Equal(t, "a.go", bubbles[0].Label)
	assert.Equal(t, 4*time.Hour, bubbles[0].Duration)
	assert.Equal(t, 1.0, bubbles[0].Size, "the longest entity gets the largest bubble")
	assert.Equal(t, "c.go", bubbles[1].Label)
	assert.InDelta(t, 0.5, bubbles[1].Size, 0.01, "bubble area, not diameter, is proportional to duration")
	assert.Equal(t, "1h 02m 03s", bubbles[1].ExactDuration())
	assert.Equal(t, "PT3723S", bubbles[1].ISODuration())
	assert.Equal(t, "4h 00m 00s", bubbles[0].ExactDuration())
	assert.Equal(t, "0h 00m 59s", EntityBubble{Duration: 59 * time.Second}.ExactDuration())
}

func TestNewEntityBubbles_Empty(t *testing.T) {
	assert.Empty(t, NewEntityBubbles(nil, 10))
	assert.Empty(t, NewEntityBubbles(entityItems(map[string]time.Duration{"https://example.com": time.Hour}), 10))
}

func TestEntityLabel_RelativePaths(t *testing.T) {
	label, path, ok := entityLabel(".github/workflows/ci.yml")
	assert.True(t, ok, "a dot directory is not a hostname")
	assert.Equal(t, "ci.yml", label)
	assert.Equal(t, ".github/workflows/ci.yml", path)

	_, _, ok = entityLabel("github.com/buluma/wakapi")
	assert.False(t, ok, "a path starting with a hostname is a URL without its scheme")
	_, _, ok = entityLabel("/home/me/wakapi/")
	assert.False(t, ok, "a directory has no file name")
}

func TestSummaryViewModel_LabelledEntities(t *testing.T) {
	file := &models.SummaryItem{Type: models.SummaryEntity, Key: "/home/me/app/main.go", Total: 60}
	site := &models.SummaryItem{Type: models.SummaryEntity, Key: "github.com", Total: 30}
	vm := SummaryViewModel{Summary: &models.Summary{Entities: models.SummaryItems{
		file,
		{Type: models.SummaryEntity, Key: "https://github.com/me/app/pull/1?token=secret", Total: 120},
		{Type: models.SummaryEntity, Key: "Inbox (3) - someone@example.com - Mail", Total: 90},
		site,
		{Type: models.SummaryEntity, Key: "unknown", Total: 10},
	}}}
	assert.Equal(t, []*models.SummaryItem{file, site}, vm.LabelledEntities(),
		"the files chart gets the entities the bubbles may show, in their order, with keys intact for the path tooltip")
	assert.Empty(t, SummaryViewModel{Summary: &models.Summary{}}.LabelledEntities())
}
