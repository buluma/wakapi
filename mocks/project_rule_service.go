package mocks

import (
	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/mock"
)

type ProjectRuleServiceMock struct {
	mock.Mock
}

func (m *ProjectRuleServiceMock) GetById(id uint) (*models.ProjectRule, error) {
	args := m.Called(id)
	rule, _ := args.Get(0).(*models.ProjectRule)
	return rule, args.Error(1)
}

func (m *ProjectRuleServiceMock) GetByUser(userId string) ([]*models.ProjectRule, error) {
	args := m.Called(userId)
	rules, _ := args.Get(0).([]*models.ProjectRule)
	return rules, args.Error(1)
}

func (m *ProjectRuleServiceMock) Create(rule *models.ProjectRule) (*models.ProjectRule, error) {
	args := m.Called(rule)
	result, _ := args.Get(0).(*models.ProjectRule)
	return result, args.Error(1)
}

func (m *ProjectRuleServiceMock) Delete(rule *models.ProjectRule) error {
	args := m.Called(rule)
	return args.Error(0)
}
