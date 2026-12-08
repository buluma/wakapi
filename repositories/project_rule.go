package repositories

import (
	"errors"
	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/models"
	"gorm.io/gorm"
)

type ProjectRuleRepository struct {
	BaseRepository
	config *config.Config
}

func NewProjectRuleRepository(db *gorm.DB) *ProjectRuleRepository {
	return &ProjectRuleRepository{BaseRepository: NewBaseRepository(db), config: config.Get()}
}

func (r *ProjectRuleRepository) GetAll() ([]*models.ProjectRule, error) {
	var rules []*models.ProjectRule
	if err := r.db.Find(&rules).Error; err != nil {
		return nil, err
	}
	return rules, nil
}

func (r *ProjectRuleRepository) GetById(id uint) (*models.ProjectRule, error) {
	rule := &models.ProjectRule{}
	if err := r.db.Where(&models.ProjectRule{ID: id}).First(rule).Error; err != nil {
		return rule, err
	}
	return rule, nil
}

func (r *ProjectRuleRepository) GetByUser(userId string) ([]*models.ProjectRule, error) {
	var rules []*models.ProjectRule
	if userId == "" {
		return rules, nil
	}
	if err := r.db.
		Where(&models.ProjectRule{UserID: userId}).
		Find(&rules).Error; err != nil {
		return rules, err
	}
	return rules, nil
}

func (r *ProjectRuleRepository) Insert(rule *models.ProjectRule) (*models.ProjectRule, error) {
	if !rule.IsValid() {
		return nil, errors.New("invalid project rule")
	}
	result := r.db.Create(rule)
	if err := result.Error; err != nil {
		return nil, err
	}
	return rule, nil
}

func (r *ProjectRuleRepository) Delete(id uint) error {
	return r.db.
		Where("id = ?", id).
		Delete(models.ProjectRule{}).Error
}
