package service

import (
	"context"
	"time"

	"payment-system/internal/domain"
	"payment-system/internal/repository"
)

type SplitService struct {
	Store  repository.TransactionalStore
	Outbox OutboxService
	Audit  AuditService
	Ledger LedgerService
}

type SplitLine struct {
	AccountNo string `json:"account_no"`
	Amount    int64  `json:"amount"`
}

type CreateSplitRequest struct {
	PayOrderNo string      `json:"pay_order_no"`
	Lines      []SplitLine `json:"lines"`
}

func (s SplitService) CreateSplit(ctx context.Context, req CreateSplitRequest) (*domain.SplitOrder, error) {
	var result *domain.SplitOrder
	err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		pay := tx.State.PayOrders[req.PayOrderNo]
		if pay == nil {
			return domain.NewError("PAY_ORDER_NOT_FOUND", "pay order not found")
		}
		if pay.PayStatus != domain.PaySuccess {
			return domain.NewError("PAY_NOT_SUCCESS", "only successful payment can be split")
		}
		var total int64
		for _, line := range req.Lines {
			if line.Amount <= 0 {
				return domain.NewError("INVALID_SPLIT_AMOUNT", "split amount must be positive")
			}
			total += line.Amount
		}
		if total != pay.PayAmount.MinorUnits() {
			return domain.NewError("SPLIT_AMOUNT_MISMATCH", "split total must equal payment amount")
		}

		now := time.Now().UTC()
		split := &domain.SplitOrder{
			SplitOrderNo: domain.NewID("SPL"),
			PayOrderNo:   pay.PayOrderNo,
			Status:       "SUCCESS",
			CreatedAt:    now,
		}
		tx.State.SplitOrders[split.SplitOrderNo] = split
		for _, line := range req.Lines {
			tx.State.SplitDetails = append(tx.State.SplitDetails, domain.SplitDetail{
				SplitOrderNo: split.SplitOrderNo,
				AccountNo:    line.AccountNo,
				Amount:       line.Amount,
			})
		}

		ledgerEntries := []LedgerEntry{{AccountNo: "merchant_pending:" + pay.MerchantID, Direction: "DEBIT", Amount: pay.PayAmount.MinorUnits()}}
		for _, line := range req.Lines {
			ledgerEntries = append(ledgerEntries, LedgerEntry{AccountNo: line.AccountNo, Direction: "CREDIT", Amount: line.Amount})
		}
		if _, err := s.Ledger.PostDoubleEntry(tx, "SPLIT_ORDER", split.SplitOrderNo, ledgerEntries); err != nil {
			return err
		}
		s.Outbox.Add(tx, "SPLIT_ORDER", split.SplitOrderNo, "SPLIT_SUCCESS", "split-events", split.SplitOrderNo, map[string]any{"split_order_no": split.SplitOrderNo})
		s.Audit.Record(tx, "SPLIT_SUCCESS", map[string]any{"split_order_no": split.SplitOrderNo, "pay_order_no": pay.PayOrderNo})
		cp := *split
		result = &cp
		return nil
	})
	return result, err
}
