package service

import (
	"context"
	"time"

	"payment-system/internal/domain"
	"payment-system/internal/repository"
)

type OutboxService struct{}

func (s OutboxService) Add(tx *repository.Tx, aggregateType, aggregateID, eventType, topic, partitionKey string, payload any) *domain.OutboxEvent {
	now := time.Now().UTC()
	event := &domain.OutboxEvent{
		EventID:       domain.NewID("EVT"),
		AggregateType: aggregateType,
		AggregateID:   aggregateID,
		EventType:      eventType,
		Topic:          topic,
		PartitionKey:   partitionKey,
		Payload:        payload,
		Status:         domain.OutboxNew,
		NextRetryAt:    now,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	tx.State.OutboxEvents[event.EventID] = event
	return event
}

type OutboxRelay struct {
	Store *repository.Store
}

func (r OutboxRelay) Relay(ctx context.Context, limit int) ([]domain.OutboxEvent, error) {
	var sent []domain.OutboxEvent
	err := r.Store.Update(ctx, func(tx *repository.Tx) error {
		for _, event := range tx.State.OutboxEvents {
			if len(sent) >= limit {
				break
			}
			if event.Status != domain.OutboxNew && event.Status != domain.OutboxFailed {
				continue
			}
			event.Status = domain.OutboxSent
			event.UpdatedAt = time.Now().UTC()
			sent = append(sent, *event)
		}
		return nil
	})
	return sent, err
}
