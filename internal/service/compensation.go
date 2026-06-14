package service

import (
	"context"
	"time"

	"payment-system/internal/domain"
	"payment-system/internal/repository"
)

type CompensationService struct {
	Store repository.TransactionalStore
	Audit AuditService
}

func (s CompensationService) CreateTask(tx *repository.Tx, taskType, bizType, bizID string, payload map[string]any) *domain.CompensationTask {
	now := time.Now().UTC()
	task := &domain.CompensationTask{
		TaskID:      domain.NewID("TASK"),
		TaskType:    taskType,
		BizType:     bizType,
		BizID:       bizID,
		Payload:     payload,
		Status:      domain.CompensationNew,
		MaxRetries:  5,
		NextRetryAt: now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	tx.State.CompensationTasks[task.TaskID] = task
	s.Audit.Record(tx, "COMPENSATION_TASK_CREATED", map[string]any{
		"task_id": task.TaskID,
		"task_type": task.TaskType,
		"biz_type": task.BizType,
		"biz_id": task.BizID,
	})
	return task
}

func (s CompensationService) RunNext(ctx context.Context, handler func(*repository.Tx, *domain.CompensationTask) error) (*domain.CompensationTask, error) {
	var result *domain.CompensationTask
	err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		var task *domain.CompensationTask
		for _, item := range tx.State.CompensationTasks {
			if item.Status == domain.CompensationNew || item.Status == domain.CompensationRetry {
				task = item
				break
			}
		}
		if task == nil {
			return nil
		}
		task.Status = domain.CompensationProcessing
		task.UpdatedAt = time.Now().UTC()
		if err := handler(tx, task); err != nil {
			task.RetryCount++
			task.LastError = err.Error()
			if task.RetryCount >= task.MaxRetries {
				task.Status = domain.CompensationDead
			} else {
				task.Status = domain.CompensationRetry
				task.NextRetryAt = time.Now().UTC().Add(time.Duration(task.RetryCount) * time.Minute)
			}
			task.UpdatedAt = time.Now().UTC()
			result = task
			return err
		}
		task.Status = domain.CompensationSuccess
		task.UpdatedAt = time.Now().UTC()
		cp := *task
		result = &cp
		return nil
	})
	return result, err
}
