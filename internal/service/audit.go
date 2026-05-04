package service

import (
	"time"

	"payment-system/internal/domain"
	"payment-system/internal/repository"
)

type AuditService struct{}

func (s AuditService) Record(tx *repository.Tx, typ string, data any) domain.AuditEvent {
	event := domain.AuditEvent{
		AuditID:   domain.NewID("AUD"),
		Type:      typ,
		Data:      data,
		CreatedAt: time.Now().UTC(),
	}
	tx.State.AuditEvents = append(tx.State.AuditEvents, event)
	return event
}
