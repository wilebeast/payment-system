package service

import (
	"time"

	"payment-system/internal/domain"
	"payment-system/internal/repository"
)

type ChannelAdapter struct{}

func (a ChannelAdapter) Prepay(tx *repository.Tx, payOrder *domain.PayOrder) map[string]any {
	now := time.Now().UTC()
	channelOrderNo := domain.NewID("CHP")
	tx.State.ChannelPayments[channelOrderNo] = &domain.ChannelPayment{
		ChannelOrderNo: channelOrderNo,
		PayOrderNo:     payOrder.PayOrderNo,
		Amount:         payOrder.PayAmount,
		Status:         "PROCESSING",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	payOrder.ChannelOrderNo = channelOrderNo
	payOrder.UpdatedAt = now
	return map[string]any{
		"channel_order_no": channelOrderNo,
		"mode":             "FAKE_QR",
	}
}

func (a ChannelAdapter) Refund(tx *repository.Tx, refundOrder *domain.RefundOrder) string {
	now := time.Now().UTC()
	channelRefundNo := domain.NewID("CHR")
	tx.State.ChannelRefunds[channelRefundNo] = &domain.ChannelRefund{
		ChannelRefundNo: channelRefundNo,
		RefundOrderNo:   refundOrder.RefundOrderNo,
		Amount:          refundOrder.RefundAmount,
		Status:          "PROCESSING",
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	refundOrder.ChannelRefundNo = channelRefundNo
	refundOrder.RefundStatus = domain.RefundProcessing
	refundOrder.UpdatedAt = now
	return channelRefundNo
}

func (a ChannelAdapter) SetPaymentResult(tx *repository.Tx, channelOrderNo, status string) error {
	payment := tx.State.ChannelPayments[channelOrderNo]
	if payment == nil {
		return domain.NewError("CHANNEL_PAYMENT_NOT_FOUND", "channel payment not found")
	}
	payment.Status = status
	payment.UpdatedAt = time.Now().UTC()
	return nil
}

func (a ChannelAdapter) SetRefundResult(tx *repository.Tx, channelRefundNo, status string) error {
	refund := tx.State.ChannelRefunds[channelRefundNo]
	if refund == nil {
		return domain.NewError("CHANNEL_REFUND_NOT_FOUND", "channel refund not found")
	}
	refund.Status = status
	refund.UpdatedAt = time.Now().UTC()
	return nil
}
