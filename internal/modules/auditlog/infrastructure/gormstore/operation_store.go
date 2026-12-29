package gormstore

import (
	"gorm.io/gorm"
	"uuuaigc.com/api/internal/modules/auditlog/domain"
)

type OperationStore struct{ db *gorm.DB }

func NewOperationStore(db *gorm.DB) *OperationStore { return &OperationStore{db: db} }
func (s *OperationStore) RecordOperation(event *domain.AdminOperationLog) error {
	return s.db.Create(event).Error
}
