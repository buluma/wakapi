package helpers

import (
	"net/http/httptest"
	"testing"

	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/assert"
)

func TestParseSummaryFilters_Entity(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/summary?entity=file.go", nil)

	filters := ParseSummaryFilters(r)

	assert.Equal(t, models.OrFilter{"file.go"}, filters.Entity)
	assert.Empty(t, filters.Branch, "an entity is a file, not a branch")
}

func TestParseSummaryFilters_EntityAndBranch(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/summary?branch=main&entity=file.go", nil)

	filters := ParseSummaryFilters(r)

	assert.Equal(t, models.OrFilter{"main"}, filters.Branch)
	assert.Equal(t, models.OrFilter{"file.go"}, filters.Entity)
}

func TestParseSummaryFilters_Branches(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/summary?project=wakapi&branches=main,%20feat/x", nil)

	filters := ParseSummaryFilters(r)

	assert.Equal(t, models.OrFilter{"main", "feat/x"}, filters.Branch, "WakaTime's branches is a comma separated list")
}

func TestParseSummaryFilters_BranchAndBranches(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/summary?branch=main&branches=dev", nil)

	filters := ParseSummaryFilters(r)

	assert.Equal(t, models.OrFilter{"main", "dev"}, filters.Branch)
}
