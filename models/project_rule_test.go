package models

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProjectRule_IsValid(t *testing.T) {
	assert.True(t, (&ProjectRule{Pattern: `^rollcall\.opsio\.space$`, Project: "rollcall"}).IsValid())
	assert.True(t, (&ProjectRule{Pattern: `~/Documents/GitHub/([^/\s]+)`, Project: "$1"}).IsValid())

	assert.False(t, (&ProjectRule{Pattern: "", Project: "rollcall"}).IsValid(), "empty pattern")
	assert.False(t, (&ProjectRule{Pattern: "rollcall", Project: " "}).IsValid(), "blank project")
	assert.False(t, (&ProjectRule{Pattern: "(unclosed", Project: "rollcall"}).IsValid(), "pattern doesn't compile")
	assert.False(t, (&ProjectRule{Pattern: strings.Repeat("a", 256), Project: "rollcall"}).IsValid(), "pattern too long")
	assert.False(t, (&ProjectRule{Pattern: "rollcall", Project: strings.Repeat("a", 256)}).IsValid(), "project too long")
}

func TestProjectRule_Resolve(t *testing.T) {
	domain := &ProjectRule{Pattern: `^rollcall\.opsio\.space$`, Project: "rollcall"}
	project, ok := domain.Resolve("rollcall.opsio.space")
	assert.True(t, ok)
	assert.Equal(t, "rollcall", project)

	_, ok = domain.Resolve("gr8r.opsio.space")
	assert.False(t, ok)

	repo := &ProjectRule{Pattern: `~/Documents/GitHub/([^/\s]+)`, Project: "$1"}
	project, ok = repo.Resolve("on_load.js — ~/Documents/GitHub/Streamline")
	assert.True(t, ok)
	assert.Equal(t, "Streamline", project, "capture groups expand into the project")

	empty := &ProjectRule{Pattern: `^(x?)rollcall`, Project: "$1"}
	_, ok = empty.Resolve("rollcall")
	assert.False(t, ok, "a rule that expands to an empty project doesn't match")

	_, ok = (&ProjectRule{Pattern: "(unclosed", Project: "x"}).Resolve("(unclosed")
	assert.False(t, ok, "an invalid pattern never matches")
}

func TestResolveProject(t *testing.T) {
	rules := []*ProjectRule{
		{Pattern: `opsio\.space$`, Project: "opsio"},
		{Pattern: `^rollcall\.`, Project: "rollcall"},
	}
	project, ok := ResolveProject(rules, "rollcall.opsio.space")
	assert.True(t, ok)
	assert.Equal(t, "opsio", project, "the first matching rule wins")

	_, ok = ResolveProject(rules, "github.com")
	assert.False(t, ok)
	_, ok = ResolveProject(nil, "github.com")
	assert.False(t, ok)
}
