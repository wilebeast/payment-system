package service

import (
	"context"
	"time"

	"payment-system/internal/domain"
	"payment-system/internal/repository"
)

type RefundService struct {
	Store   *repository.Store
	Outbox  OutboxService
	Audit   AuditService
	Channel ChannelAdapter
	Ledger  LedgerService
}

type CreateRefundRequest struct {
	PayOrderNo      string `json:"pay_order_no"`
	RefundRequestNo string `json:"refund_request_no"`
	Amount          int64  `json:"amount"`
	Reason          string `json:"reason"`
}

func (s RefundService) CreateRefund(ctx context.Context, req CreateRefundRequest) (*domain.RefundOrder, error) {
	var result *domain.RefundOrder
	err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		if existingNo := tx.State.RefundRequestIndex[req.RefundRequestNo]; existingNo != "" {
			existing := tx.State.RefundOrders[existingNo]
			cp := *existing
			result = &cp
			return nil
		}
		pay := tx.State.PayOrders[req.PayOrderNo]
		if pay == nil {
			return domain.NewError("PAY_ORDER_NOT_FOUND", "pay order not found")
		}
		if pay.PayStatus != domain.PaySuccess {
			return domain.NewError("PAY_NOT_SUCCESS", "only successful payment can be refunded")
		}
		if req.Amount <= 0 {
			return domain.NewError("INVALID_REFUND_AMOUNT", "refund amount must be positive")
		}
		if pay.AvailableRefundAmount < req.Amount {
			return domain.NewError("OVER_REFUND", "refund amount exceeds available refundable amount")
		}

		now := time.Now().UTC()
		refund := &domain.RefundOrder{
			RefundOrderNo:   domain.NewID("RF"),
			PayOrderNo:      req.PayOrderNo,
			RefundRequestNo: req.RefundRequestNo,
			RefundAmount:    req.Amount,
			RefundStatus:    domain.RefundInit,
			Reason:          req.Reason,
			Version:         1,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		pay.AvailableRefundAmount -= req.Amount
		pay.RefundFrozenAmount += req.Amount
		pay.Version++
		pay.UpdatedAt = now

		tx.State.RefundOrders[refund.RefundOrderNo] = refund
		tx.State.RefundRequestIndex[req.RefundRequestNo] = refund.RefundOrderNo
		s.Outbox.Add(tx, "REFUND_ORDER", refund.RefundOrderNo, "REFUND_REQUEST_CREATED", "refund-events", refund.RefundOrderNo, map[string]any{"refund_order_no": refund.RefundOrderNo})
		s.Audit.Record(tx, "REFUND_CREATED", map[string]any{"refund_order_no": refund.RefundOrderNo, "pay_order_no": refund.PayOrderNo})
		cp := *refund
		result = &cp
		return nil
	})
	return result, err
}

func (s RefundService) SubmitRefundToChannel(ctx context.Context, refundOrderNo string) (*domain.RefundOrder, error) {
	var result *domain.RefundOrder
	err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		refund := tx.State.RefundOrders[refundOrderNo]
		if refund == nil {
			return domain.NewError("REFUND_ORDER_NOT_FOUND", "refund order not found")
		}
		if refund.RefundStatus == domain.RefundSuccess {
			cp := *refund
			result = &cp
			return nil
		}
		if refund.ChannelRefundNo == "" {
			s.Channel.Refund(tx, refund)
		}
		s.Audit.Record(tx, "REFUND_CHANNEL_REQUESTED", map[string]any{"refund_order_no": refund.RefundOrderNo, "channel_refund_no": refund.ChannelRefundNo})
		cp := *refund
		result = &cp
		return nil
	})
	return result, err
}

func (s RefundService) MarkRefundSuccess(ctx context.Context, refundOrderNo, source string) (*domain.RefundOrder, error) {
	var result *domain.RefundOrder
	err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		refund := tx.State.RefundOrders[refundOrderNo]
		if refund == nil {
			return domain.NewError("REFUND_ORDER_NOT_FOUND", "refund order not found")
		}
		if refund.RefundStatus == domain.RefundSuccess {
			cp := *refund
			result = &cp
			return nil
		}
		pay := tx.State.PayOrders[refund.PayOrderNo]
		if pay == nil {
			return domain.NewError("PAY_ORDER_NOT_FOUND", "pay order not found")
		}
		if pay.RefundFrozenAmount < refund.RefundAmount {
			return domain.NewError("REFUND_FROZEN_AMOUNT_INVALID", "frozen refund amount is less than refund amount")
		}
		now := time.Now().UTC()
		refund.RefundStatus = domain.RefundSuccess
		refund.SuccessAt = &now
		refund.Version++
		refund.UpdatedAt = now
		pay.RefundFrozenAmount -= refund.RefundAmount
		pay.RefundedAmount += refund.RefundAmount
		pay.Version++
		pay.UpdatedAt = now

		_, err := s.Ledger.PostDoubleEntry(tx, "REFUND_ORDER", refund.RefundOrderNo, []LedgerEntry{
			{AccountNo: "merchant_pending:" + pay.MerchantID, Direction: "DEBIT", Amount: refund.RefundAmount},
			{AccountNo: "user:" + pay.BusinessOrderNo, Direction: "CREDIT", Amount: refund.RefundAmount},
		})
		if err != nil {
			return err
		}
		s.Outbox.Add(tx, "REFUND_ORDER", refund.RefundOrderNo, "REFUND_SUCCESS", "refund-events", refund.RefundOrderNo, map[string]any{"refund_order_no": refund.RefundOrderNo})
		s.Audit.Record(tx, "REFUND_SUCCESS", map[string]any{"refund_order_no": refund.RefundOrderNo, "source": source})
		cp := *refund
		result = &cp
		return nil
	})
	return result, err
}

func (s RefundService) MarkRefundFailed(ctx context.Context, refundOrderNo, reason string) (*domain.RefundOrder, error) {
	var result *domain.RefundOrder
	err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		refund := tx.State.RefundOrders[refundOrderNo]
		if refund == nil {
			return domain.NewError("REFUND_ORDER_NOT_FOUND", "refund order not found")
		}
		if refund.RefundStatus == domain.RefundSuccess {
			return domain.NewError("REFUND_ALREADY_SUCCESS", "successful refund cannot be failed")
		}
		pay := tx.State.PayOrders[refund.PayOrderNo]
		if pay == nil {
			return domain.NewError("PAY_ORDER_NOT_FOUND", "pay order not found")
		}
		if refund.RefundStatus != domain.RefundFailed {
			pay.RefundFrozenAmount -= refund.RefundAmount
			pay.AvailableRefundAmount += refund.RefundAmount
		}
		refund.RefundStatus = domain.RefundFailed
		refund.Version++
		refund.UpdatedAt = time.Now().UTC()
		pay.Version++
		pay.UpdatedAt = refund.UpdatedAt
		s.Outbox.Add(tx, "REFUND_ORDER", refund.RefundOrderNo, "REFUND_FAILED", "refund-events", refund.RefundOrderNo, map[string]any{"refund_order_no": refund.RefundOrderNo, "reason": reason})
		s.Audit.Record(tx, "REFUND_FAILED", map[string]any{"refund_order_no": refund.RefundOrderNo, "reason": reason})
		cp := *refund
		result = &cp
		return nil
	})
	return result, err
}

func (s RefundService) HandleRefundCallback(ctx context.Context, channelRefundNo, channelStatus string) (*domain.RefundOrder, error) {
	var refundOrderNo string
	if err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		if err := s.Channel.SetRefundResult(tx, channelRefundNo, channelStatus); err != nil {
			return err
		}
		refund := tx.State.ChannelRefunds[channelRefundNo]
		refundOrderNo = refund.RefundOrderNo
		s.Audit.Record(tx, "REFUND_CALLBACK_RECEIVED", map[string]any{"channel_refund_no": channelRefundNo, "status": channelStatus})
		return nil
	}); err != nil {
		return nil, err
	}
	if channelStatus == "SUCCESS" {
		return s.MarkRefundSuccess(ctx, refundOrderNo, "channel callback")
	}
	if channelStatus == "FAILED" {
		return s.MarkRefundFailed(ctx, refundOrderNo, "channel callback failed")
	}
	var result *domain.RefundOrder
	err := s.Store.View(ctx, func(tx *repository.Tx) error {
		refund := tx.State.RefundOrders[refundOrderNo]
		if refund == nil {
			return domain.NewError("REFUND_ORDER_NOT_FOUND", "refund order not found")
		}
		cp := *refund
		result = &cp
		return nil
	})
	return result, err
}
