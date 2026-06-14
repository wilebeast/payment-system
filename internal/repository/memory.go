package repository

import (
	"context"
	"sync"

	"payment-system/internal/domain"
)

type TransactionalStore interface {
	View(ctx context.Context, fn func(*Tx) error) error
	Update(ctx context.Context, fn func(*Tx) error) error
}

type MemoryStore struct {
	mu    sync.Mutex
	state *State
}

type State struct {
	BusinessOrders      map[string]*domain.BusinessOrder
	PayOrders           map[string]*domain.PayOrder
	PayOrderStateLogs   []domain.StateLog
	ChannelPayments     map[string]*domain.ChannelPayment
	ChannelRefunds      map[string]*domain.ChannelRefund
	RefundOrders        map[string]*domain.RefundOrder
	RefundRequestIndex  map[string]string
	SplitOrders         map[string]*domain.SplitOrder
	SplitDetails        []domain.SplitDetail
	SettlementDetails   []domain.SettlementDetail
	AccountBalances     map[string]int64
	OutboxEvents        map[string]*domain.OutboxEvent
	CompensationTasks   map[string]*domain.CompensationTask
	AuditEvents         []domain.AuditEvent
	ProcessedEventIndex map[string]bool
}

type Tx struct {
	State *State
}

func NewStore() *MemoryStore {
	return NewMemoryStore()
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{state: NewState()}
}

func NewState() *State {
	return &State{
		BusinessOrders:      map[string]*domain.BusinessOrder{},
		PayOrders:           map[string]*domain.PayOrder{},
		PayOrderStateLogs:   []domain.StateLog{},
		ChannelPayments:     map[string]*domain.ChannelPayment{},
		ChannelRefunds:      map[string]*domain.ChannelRefund{},
		RefundOrders:        map[string]*domain.RefundOrder{},
		RefundRequestIndex:  map[string]string{},
		SplitOrders:         map[string]*domain.SplitOrder{},
		SplitDetails:        []domain.SplitDetail{},
		SettlementDetails:   []domain.SettlementDetail{},
		AccountBalances:     map[string]int64{},
		OutboxEvents:        map[string]*domain.OutboxEvent{},
		CompensationTasks:   map[string]*domain.CompensationTask{},
		AuditEvents:         []domain.AuditEvent{},
		ProcessedEventIndex: map[string]bool{},
	}
}

func (s *MemoryStore) View(ctx context.Context, fn func(*Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(&Tx{State: cloneState(s.state)})
}

func (s *MemoryStore) Update(ctx context.Context, fn func(*Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	draft := cloneState(s.state)
	if err := fn(&Tx{State: draft}); err != nil {
		return err
	}
	s.state = draft
	return nil
}

func cloneState(src *State) *State {
	dst := NewState()
	for k, v := range src.BusinessOrders {
		cp := *v
		dst.BusinessOrders[k] = &cp
	}
	for k, v := range src.PayOrders {
		cp := *v
		dst.PayOrders[k] = &cp
	}
	dst.PayOrderStateLogs = append(dst.PayOrderStateLogs, src.PayOrderStateLogs...)
	for k, v := range src.ChannelPayments {
		cp := *v
		dst.ChannelPayments[k] = &cp
	}
	for k, v := range src.ChannelRefunds {
		cp := *v
		dst.ChannelRefunds[k] = &cp
	}
	for k, v := range src.RefundOrders {
		cp := *v
		dst.RefundOrders[k] = &cp
	}
	for k, v := range src.RefundRequestIndex {
		dst.RefundRequestIndex[k] = v
	}
	for k, v := range src.SplitOrders {
		cp := *v
		dst.SplitOrders[k] = &cp
	}
	dst.SplitDetails = append(dst.SplitDetails, src.SplitDetails...)
	dst.SettlementDetails = append(dst.SettlementDetails, src.SettlementDetails...)
	for k, v := range src.AccountBalances {
		dst.AccountBalances[k] = v
	}
	for k, v := range src.OutboxEvents {
		cp := *v
		dst.OutboxEvents[k] = &cp
	}
	for k, v := range src.CompensationTasks {
		cp := *v
		if v.Payload != nil {
			cp.Payload = map[string]any{}
			for pk, pv := range v.Payload {
				cp.Payload[pk] = pv
			}
		}
		dst.CompensationTasks[k] = &cp
	}
	dst.AuditEvents = append(dst.AuditEvents, src.AuditEvents...)
	for k, v := range src.ProcessedEventIndex {
		dst.ProcessedEventIndex[k] = v
	}
	return dst
}
