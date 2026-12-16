package service

import (
	"testing"

	"YoudaoNoteLm/internal/model/entity"
	"YoudaoNoteLm/internal/repository"
)

type unavailableReimportRepo struct {
	repository.SourceRepository
}

func (unavailableReimportRepo) FindUnvectorizedByUserID(uint) ([]*entity.Source, error) {
	return []*entity.Source{{BaseEntity: entity.BaseEntity{ID: 1}}}, nil
}

func TestReimportReturnsErrorWhenIngestionUnavailable(t *testing.T) {
	svc := NewSourceService(unavailableReimportRepo{}, nil, nil, nil)
	if count, err := svc.ReimportAll(7); err == nil || count != 0 {
		t.Fatalf("ReimportAll must report unavailable ingestion, got count=%d err=%v", count, err)
	}
	if count, err := svc.ReimportSelected([]uint{1}); err == nil || count != 0 {
		t.Fatalf("ReimportSelected must report unavailable ingestion, got count=%d err=%v", count, err)
	}
}
