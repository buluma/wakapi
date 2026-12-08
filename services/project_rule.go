package services

import (
	"errors"
	"time"

	"github.com/jellydator/ttlcache/v3"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/repositories"
)

/*
 How project rules work:
 - Heartbeats sent without a project, e.g. browser domains or app window titles, get the project of the first rule (in creation order) whose pattern matches their entity.
 - Rules are applied when heartbeats are stored, and to already stored heartbeats when a rule is added (see HeartbeatService.ApplyProjectRules).
   Unlike language mappings they are written to the database, so that project filters and durations, which read the stored column, see them.
 - Rules only ever fill an empty project, so no data sent by a client is overwritten. Deleting a rule doesn't revert heartbeats it already assigned.
*/

type ProjectRuleService struct {
	cache      *ttlcache.Cache[string, []*models.ProjectRule]
	repository repositories.IProjectRuleRepository
}

func NewProjectRuleService(projectRuleRepo repositories.IProjectRuleRepository) *ProjectRuleService {
	c := ttlcache.New[string, []*models.ProjectRule](
		ttlcache.WithTTL[string, []*models.ProjectRule](24*time.Hour),
		ttlcache.WithDisableTouchOnHit[string, []*models.ProjectRule](),
	)
	go c.Start()

	return &ProjectRuleService{
		repository: projectRuleRepo,
		cache:      c,
	}
}

func (srv *ProjectRuleService) GetById(id uint) (*models.ProjectRule, error) {
	return srv.repository.GetById(id)
}

func (srv *ProjectRuleService) GetByUser(userId string) ([]*models.ProjectRule, error) {
	if item := srv.cache.Get(userId); item != nil {
		return item.Value(), nil
	}

	rules, err := srv.repository.GetByUser(userId)
	if err != nil {
		return nil, err
	}
	srv.cache.Set(userId, rules, ttlcache.DefaultTTL)
	return rules, nil
}

func (srv *ProjectRuleService) Create(rule *models.ProjectRule) (*models.ProjectRule, error) {
	result, err := srv.repository.Insert(rule)
	if err != nil {
		return nil, err
	}
	srv.cache.Delete(result.UserID)
	return result, nil
}

func (srv *ProjectRuleService) Delete(rule *models.ProjectRule) error {
	if rule.UserID == "" {
		return errors.New("no user id specified")
	}
	err := srv.repository.Delete(rule.ID)
	srv.cache.Delete(rule.UserID)
	return err
}
