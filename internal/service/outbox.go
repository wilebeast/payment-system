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
	Store     repository.TransactionalStore
	Publisher EventPublisher
}

type EventPublisher interface {
	Publish(ctx context.Context, event domain.OutboxEvent) error
}

func (r OutboxRelay) Relay(ctx context.Context, limit int) ([]domain.OutboxEvent, error) {
	var candidates []domain.OutboxEvent
	if err := r.Store.View(ctx, func(tx *repository.Tx) error {
		for _, event := range tx.State.OutboxEvents {
			if len(candidates) >= limit {
				break
			}
			if event.Status != domain.OutboxNew && event.Status != domain.OutboxFailed {
				continue
			}
			candidates = append(candidates, *event)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	var sent []domain.OutboxEvent
	for _, candidate := range candidates {
		var publishErr error
		if r.Publisher != nil {
			publishErr = r.Publisher.Publish(ctx, candidate)
		}
		if err := r.Store.Update(ctx, func(tx *repository.Tx) error {
			event := tx.State.OutboxEvents[candidate.EventID]
			if event == nil || (event.Status != domain.OutboxNew && event.Status != domain.OutboxFailed) {
				return nil
			}
			if publishErr != nil {
				event.Status = domain.OutboxFailed
				event.RetryCount++
				event.NextRetryAt = time.Now().UTC().Add(time.Duration(event.RetryCount) * time.Second)
				event.UpdatedAt = time.Now().UTC()
				return nil
			}
			event.Status = domain.OutboxSent
			event.UpdatedAt = time.Now().UTC()
			sent = append(sent, *event)
			return nil
		}); err != nil {
			return sent, err
		}
		if publishErr != nil {
			return sent, publishErr
		}
	}
	return sent, nil
}
