package service

import "payment-system/internal/repository"

type App struct {
	Store        repository.TransactionalStore
	Audit        AuditService
	Outbox       OutboxService
	Channel      ChannelAdapter
	Ledger       LedgerService
	Compensation CompensationService
	Payment      PaymentService
	Refund       RefundService
	Split        SplitService
	OutboxRelay  OutboxRelay
}

func NewApp() *App {
	return NewAppWithStore(repository.NewMemoryStore(), nil)
}

func NewAppWithStore(store repository.TransactionalStore, publisher EventPublisher) *App {
	audit := AuditService{}
	outbox := OutboxService{}
	channel := ChannelAdapter{}
	ledger := LedgerService{Outbox: outbox, Audit: audit}
	comp := CompensationService{Store: store, Audit: audit}
	app := &App{
		Store:        store,
		Audit:        audit,
		Outbox:       outbox,
		Channel:      channel,
		Ledger:       ledger,
		Compensation: comp,
		OutboxRelay:  OutboxRelay{Store: store, Publisher: publisher},
	}
	app.Payment = PaymentService{
		Store:        store,
		Outbox:       outbox,
		Audit:        audit,
		Channel:      channel,
		Ledger:       ledger,
		Compensation: comp,
	}
	app.Refund = RefundService{
		Store:   store,
		Outbox:  outbox,
		Audit:   audit,
		Channel: channel,
		Ledger:  ledger,
	}
	app.Split = SplitService{
		Store:  store,
		Outbox: outbox,
		Audit:  audit,
		Ledger: ledger,
	}
	return app
}
