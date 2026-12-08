package models

import (
	"regexp"
	"strings"
	"sync"
)

const projectRuleMaxLength = 255

// ProjectRule assigns a project to heartbeats sent without one, e.g. browser domains or app window titles, whose entity matches Pattern.
// Project may reference capture groups of Pattern, e.g. "$1".
type ProjectRule struct {
	ID      uint   `json:"id" gorm:"primary_key"`
	User    *User  `json:"-" gorm:"not null; constraint:OnUpdate:CASCADE,OnDelete:CASCADE"`
	UserID  string `json:"-" gorm:"not null; index:idx_project_rule_user; uniqueIndex:idx_project_rule_composite"`
	Pattern string `json:"pattern" gorm:"uniqueIndex:idx_project_rule_composite; type:varchar(255)"`
	Project string `json:"project" gorm:"type:varchar(255)"`

	// compiled once per loaded rule, since rules are matched against every incoming heartbeat
	compileOnce sync.Once
	re          *regexp.Regexp
}

func (r *ProjectRule) compiled() *regexp.Regexp {
	r.compileOnce.Do(func() {
		r.re, _ = regexp.Compile(r.Pattern)
	})
	return r.re
}

func (r *ProjectRule) IsValid() bool {
	if r.Pattern == "" || len(r.Pattern) > projectRuleMaxLength {
		return false
	}
	if strings.TrimSpace(r.Project) == "" || len(r.Project) > projectRuleMaxLength {
		return false
	}
	_, err := regexp.Compile(r.Pattern)
	return err == nil
}

// Resolve returns the project for the given entity, or false if the rule doesn't match it.
func (r *ProjectRule) Resolve(entity string) (string, bool) {
	re := r.compiled()
	if re == nil {
		return "", false
	}
	match := re.FindStringSubmatchIndex(entity)
	if match == nil {
		return "", false
	}
	project := strings.TrimSpace(string(re.ExpandString(nil, r.Project, entity, match)))
	return project, project != ""
}

// ResolveProject returns the project of the first rule matching the entity, or false if none does.
func ResolveProject(rules []*ProjectRule, entity string) (string, bool) {
	for _, rule := range rules {
		if project, ok := rule.Resolve(entity); ok {
			return project, true
		}
	}
	return "", false
}
