package service

import (
	"context"
	"time"

	"payment-system/internal/domain"
	"payment-system/internal/repository"
)

type PaymentService struct {
	Store        repository.TransactionalStore
	Outbox       OutboxService
	Audit        AuditService
	Channel      ChannelAdapter
	Ledger       LedgerService
	Compensation CompensationService
}

type CreateBusinessOrderRequest struct {
	BusinessOrderNo string `json:"business_order_no"`
	MerchantID      string `json:"merchant_id"`
	Amount          int64  `json:"amount"`
	Currency        string `json:"currency"`
}

type CreatePaymentRequest struct {
	BusinessOrderNo string    `json:"business_order_no"`
	MerchantID      string    `json:"merchant_id"`
	Amount          int64     `json:"amount"`
	Currency        string    `json:"currency"`
	Channel         string    `json:"channel"`
	ExpireAt        time.Time `json:"expire_at"`
}

type CreatePaymentResponse struct {
	PayOrder          *domain.PayOrder `json:"pay_order"`
	ChannelPayPayload map[string]any   `json:"channel_pay_payload"`
}

func (s PaymentService) CreateBusinessOrder(ctx context.Context, req CreateBusinessOrderRequest) (*domain.BusinessOrder, error) {
	var order *domain.BusinessOrder
	err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		if req.BusinessOrderNo == "" {
			req.BusinessOrderNo = domain.NewID("BIZ")
		}
		if existing := tx.State.BusinessOrders[req.BusinessOrderNo]; existing != nil {
			cp := *existing
			order = &cp
			return nil
		}
		amount, err := domain.NewMoneyFromMinorUnits(req.Amount, req.Currency)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		created := &domain.BusinessOrder{
			BusinessOrderNo: req.BusinessOrderNo,
			MerchantID:      req.MerchantID,
			Amount:          amount,
			Status:          domain.BusinessOrderCreated,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		tx.State.BusinessOrders[created.BusinessOrderNo] = created
		s.Audit.Record(tx, "BUSINESS_ORDER_CREATED", map[string]any{"business_order_no": created.BusinessOrderNo})
		cp := *created
		order = &cp
		return nil
	})
	return order, err
}

func (s PaymentService) CreatePayment(ctx context.Context, req CreatePaymentRequest) (*CreatePaymentResponse, error) {
	var resp *CreatePaymentResponse
	err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		biz := tx.State.BusinessOrders[req.BusinessOrderNo]
		if biz == nil {
			return domain.NewError("BUSINESS_ORDER_NOT_FOUND", "business order not found")
		}
		if biz.Status == domain.BusinessOrderPaid {
			return domain.NewError("BUSINESS_ORDER_ALREADY_PAID", "business order already paid")
		}
		payAmount, err := domain.NewMoneyFromMinorUnits(req.Amount, req.Currency)
		if err != nil {
			return err
		}
		amountCmp, err := payAmount.Cmp(biz.Amount)
		if err != nil {
			return domain.NewError("PAY_AMOUNT_MISMATCH", "payment amount must match business order amount")
		}
		if amountCmp != 0 {
			return domain.NewError("PAY_AMOUNT_MISMATCH", "payment amount must match business order amount")
		}
		now := time.Now().UTC()
		if req.ExpireAt.IsZero() {
			req.ExpireAt = now.Add(15 * time.Minute)
		}
		zero := domain.MustZeroMoney(payAmount.Currency())
		pay := &domain.PayOrder{
			PayOrderNo:            domain.NewID("PAY"),
			BusinessOrderNo:       req.BusinessOrderNo,
			MerchantID:            req.MerchantID,
			PayAmount:             payAmount,
			PaidAmount:            zero,
			AvailableRefundAmount: zero,
			RefundFrozenAmount:    zero,
			RefundedAmount:        zero,
			Channel:               req.Channel,
			PayStatus:             domain.PayProcessing,
			ControlStatus:         domain.ControlNone,
			ExceptionStatus:       domain.ExceptionNone,
			ExpireAt:              req.ExpireAt,
			Version:               1,
			CreatedAt:             now,
			UpdatedAt:             now,
		}
		payload := s.Channel.Prepay(tx, pay)
		tx.State.PayOrders[pay.PayOrderNo] = pay
		s.logPayState(tx, pay.PayOrderNo, "", string(pay.PayStatus), "create payment")
		s.Outbox.Add(tx, "PAY_ORDER", pay.PayOrderNo, "PAYMENT_CREATED", "payment-events", pay.PayOrderNo, map[string]any{"pay_order_no": pay.PayOrderNo})
		s.Audit.Record(tx, "PAYMENT_CREATED", map[string]any{"pay_order_no": pay.PayOrderNo})
		cp := *pay
		resp = &CreatePaymentResponse{PayOrder: &cp, ChannelPayPayload: payload}
		return nil
	})
	return resp, err
}

func (s PaymentService) MarkPaymentSuccess(ctx context.Context, payOrderNo, source string) (*domain.PayOrder, error) {
	var result *domain.PayOrder
	err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		pay := tx.State.PayOrders[payOrderNo]
		if pay == nil {
			return domain.NewError("PAY_ORDER_NOT_FOUND", "pay order not found")
		}
		if pay.PayStatus == domain.PaySuccess {
			cp := *pay
			result = &cp
			return nil
		}
		if pay.PayStatus == domain.PayClosed || pay.PayStatus == domain.PayClosing {
			pay.ExceptionStatus = domain.ExceptionSuccessAfterClose
			pay.ControlStatus = domain.ControlCloseAccepted
			s.Compensation.CreateTask(tx, "TRIGGER_REFUND", "PAY_ORDER", pay.PayOrderNo, map[string]any{"reason": "success after close"})
		}
		from := pay.PayStatus
		now := time.Now().UTC()
		pay.PayStatus = domain.PaySuccess
		pay.PaidAmount = pay.PayAmount
		usedRefundAmount, err := pay.RefundedAmount.Add(pay.RefundFrozenAmount)
		if err != nil {
			return err
		}
		pay.AvailableRefundAmount, err = pay.PayAmount.Sub(usedRefundAmount)
		if err != nil {
			return err
		}
		pay.PaidAt = &now
		pay.Version++
		pay.UpdatedAt = now
		s.logPayState(tx, pay.PayOrderNo, string(from), string(pay.PayStatus), source)

		biz := tx.State.BusinessOrders[pay.BusinessOrderNo]
		if biz != nil && biz.Status == domain.BusinessOrderCreated {
			biz.Status = domain.BusinessOrderPaid
			biz.PaidPayOrderNo = pay.PayOrderNo
			biz.UpdatedAt = now
		} else if biz != nil && biz.Status != domain.BusinessOrderPaid {
			s.Compensation.CreateTask(tx, "TRIGGER_REFUND", "PAY_ORDER", pay.PayOrderNo, map[string]any{"reason": "business not fulfillable"})
		}

		_, err = s.Ledger.PostDoubleEntry(tx, "PAY_ORDER", pay.PayOrderNo, []LedgerEntry{
			{AccountNo: "user:" + pay.BusinessOrderNo, Direction: "DEBIT", Amount: pay.PayAmount.MinorUnits()},
			{AccountNo: "merchant_pending:" + pay.MerchantID, Direction: "CREDIT", Amount: pay.PayAmount.MinorUnits()},
		})
		if err != nil {
			return err
		}
		s.Outbox.Add(tx, "PAY_ORDER", pay.PayOrderNo, "PAYMENT_SUCCESS", "payment-events", pay.PayOrderNo, map[string]any{"pay_order_no": pay.PayOrderNo})
		s.Audit.Record(tx, "PAYMENT_SUCCESS", map[string]any{"pay_order_no": pay.PayOrderNo, "source": source})
		cp := *pay
		result = &cp
		return nil
	})
	return result, err
}

func (s PaymentService) ClosePayment(ctx context.Context, payOrderNo string) (*domain.PayOrder, error) {
	var result *domain.PayOrder
	err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		pay := tx.State.PayOrders[payOrderNo]
		if pay == nil {
			return domain.NewError("PAY_ORDER_NOT_FOUND", "pay order not found")
		}
		if pay.PayStatus == domain.PaySuccess {
			pay.ControlStatus = domain.ControlCloseRejected
			pay.ExceptionStatus = domain.ExceptionCloseAfterSuccess
			s.Compensation.CreateTask(tx, "CHECK_FULFILL_OR_REFUND", "PAY_ORDER", pay.PayOrderNo, map[string]any{"reason": "close after success"})
			cp := *pay
			result = &cp
			return nil
		}
		from := pay.PayStatus
		pay.PayStatus = domain.PayClosed
		pay.ControlStatus = domain.ControlCloseConfirmed
		pay.Version++
		pay.UpdatedAt = time.Now().UTC()
		s.logPayState(tx, pay.PayOrderNo, string(from), string(pay.PayStatus), "close payment")
		s.Outbox.Add(tx, "PAY_ORDER", pay.PayOrderNo, "PAYMENT_CLOSED", "payment-events", pay.PayOrderNo, map[string]any{"pay_order_no": pay.PayOrderNo})
		cp := *pay
		result = &cp
		return nil
	})
	return result, err
}

func (s PaymentService) HandlePaymentCallback(ctx context.Context, channelOrderNo, channelStatus string) (*domain.PayOrder, error) {
	var payOrderNo string
	if err := s.Store.Update(ctx, func(tx *repository.Tx) error {
		if err := s.Channel.SetPaymentResult(tx, channelOrderNo, channelStatus); err != nil {
			return err
		}
		payment := tx.State.ChannelPayments[channelOrderNo]
		payOrderNo = payment.PayOrderNo
		s.Audit.Record(tx, "PAYMENT_CALLBACK_RECEIVED", map[string]any{"channel_order_no": channelOrderNo, "status": channelStatus})
		return nil
	}); err != nil {
		return nil, err
	}
	if channelStatus == "SUCCESS" {
		return s.MarkPaymentSuccess(ctx, payOrderNo, "channel callback")
	}
	var result *domain.PayOrder
	err := s.Store.View(ctx, func(tx *repository.Tx) error {
		pay := tx.State.PayOrders[payOrderNo]
		if pay == nil {
			return domain.NewError("PAY_ORDER_NOT_FOUND", "pay order not found")
		}
		cp := *pay
		result = &cp
		return nil
	})
	return result, err
}

func (s PaymentService) logPayState(tx *repository.Tx, id, from, to, reason string) {
	tx.State.PayOrderStateLogs = append(tx.State.PayOrderStateLogs, domain.StateLog{
		AggregateType: "PAY_ORDER",
		AggregateID:   id,
		From:          from,
		To:            to,
		Reason:        reason,
		CreatedAt:     time.Now().UTC(),
	})
}
