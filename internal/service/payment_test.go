package service_test

import (
	"context"
	"testing"

	"payment-system/internal/domain"
	"payment-system/internal/repository"
	"payment-system/internal/service"
)

func TestPaymentSuccessIsIdempotentAndLedgerIsAppendOnly(t *testing.T) {
	ctx := context.Background()
	app := service.NewApp()

	_, err := app.Payment.CreateBusinessOrder(ctx, service.CreateBusinessOrderRequest{
		BusinessOrderNo: "BIZ001",
		MerchantID:      "M001",
		Amount:          10000,
		Currency:        "CNY",
	})
	if err != nil {
		t.Fatal(err)
	}
	payment, err := app.Payment.CreatePayment(ctx, service.CreatePaymentRequest{
		BusinessOrderNo: "BIZ001",
		MerchantID:      "M001",
		Amount:          10000,
		Currency:        "CNY",
		Channel:         "FAKE",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := app.Payment.MarkPaymentSuccess(ctx, payment.PayOrder.PayOrderNo, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Payment.MarkPaymentSuccess(ctx, payment.PayOrder.PayOrderNo, "duplicate"); err != nil {
		t.Fatal(err)
	}

	var ledgerCount int
	err = app.Store.View(ctx, func(tx *repository.Tx) error {
		ledgerCount = len(tx.State.SettlementDetails)
		pay := tx.State.PayOrders[payment.PayOrder.PayOrderNo]
		if pay.PaidAmount.MinorUnits() != 10000 || pay.AvailableRefundAmount.MinorUnits() != 10000 {
			t.Fatalf("unexpected payment amounts: %+v", pay)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ledgerCount != 2 {
		t.Fatalf("duplicate success should not duplicate ledger entries, got %d", ledgerCount)
	}
}

func TestRefundFreezesAmountAndPreventsOverRefund(t *testing.T) {
	ctx := context.Background()
	app, payOrderNo := paidOrder(t, ctx)

	refund, err := app.Refund.CreateRefund(ctx, service.CreateRefundRequest{
		PayOrderNo:      payOrderNo,
		RefundRequestNo: "RQ001",
		Amount:          3000,
		Reason:          "partial",
	})
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := app.Refund.CreateRefund(ctx, service.CreateRefundRequest{
		PayOrderNo:      payOrderNo,
		RefundRequestNo: "RQ001",
		Amount:          3000,
		Reason:          "duplicate",
	})
	if err != nil {
		t.Fatal(err)
	}
	if duplicate.RefundOrderNo != refund.RefundOrderNo {
		t.Fatalf("refund idempotency failed: %s != %s", duplicate.RefundOrderNo, refund.RefundOrderNo)
	}
	if _, err := app.Refund.CreateRefund(ctx, service.CreateRefundRequest{
		PayOrderNo:      payOrderNo,
		RefundRequestNo: "RQ002",
		Amount:          8000,
		Reason:          "over refund",
	}); err == nil {
		t.Fatal("expected over refund error")
	}

	err = app.Store.View(ctx, func(tx *repository.Tx) error {
		pay := tx.State.PayOrders[payOrderNo]
		if pay.AvailableRefundAmount.MinorUnits() != 7000 || pay.RefundFrozenAmount.MinorUnits() != 3000 || pay.RefundedAmount.MinorUnits() != 0 {
			t.Fatalf("unexpected refund amounts before success: %+v", pay)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := app.Refund.MarkRefundSuccess(ctx, refund.RefundOrderNo, "test"); err != nil {
		t.Fatal(err)
	}
	err = app.Store.View(ctx, func(tx *repository.Tx) error {
		pay := tx.State.PayOrders[payOrderNo]
		if pay.AvailableRefundAmount.MinorUnits() != 7000 || pay.RefundFrozenAmount.MinorUnits() != 0 || pay.RefundedAmount.MinorUnits() != 3000 {
			t.Fatalf("unexpected refund amounts after success: %+v", pay)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSuccessAfterCloseCreatesCompensationTaskInPaymentTransaction(t *testing.T) {
	ctx := context.Background()
	app := service.NewApp()
	_, err := app.Payment.CreateBusinessOrder(ctx, service.CreateBusinessOrderRequest{
		BusinessOrderNo: "BIZ002",
		MerchantID:      "M001",
		Amount:          5000,
		Currency:        "CNY",
	})
	if err != nil {
		t.Fatal(err)
	}
	payment, err := app.Payment.CreatePayment(ctx, service.CreatePaymentRequest{
		BusinessOrderNo: "BIZ002",
		MerchantID:      "M001",
		Amount:          5000,
		Currency:        "CNY",
		Channel:         "FAKE",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Payment.ClosePayment(ctx, payment.PayOrder.PayOrderNo); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Payment.MarkPaymentSuccess(ctx, payment.PayOrder.PayOrderNo, "late callback"); err != nil {
		t.Fatal(err)
	}

	err = app.Store.View(ctx, func(tx *repository.Tx) error {
		pay := tx.State.PayOrders[payment.PayOrder.PayOrderNo]
		if pay.ExceptionStatus != domain.ExceptionSuccessAfterClose {
			t.Fatalf("expected success-after-close exception, got %s", pay.ExceptionStatus)
		}
		if len(tx.State.CompensationTasks) != 1 {
			t.Fatalf("expected one compensation task, got %d", len(tx.State.CompensationTasks))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSplitPostsAppendOnlyLedgerEntries(t *testing.T) {
	ctx := context.Background()
	app, payOrderNo := paidOrder(t, ctx)

	split, err := app.Split.CreateSplit(ctx, service.CreateSplitRequest{
		PayOrderNo: payOrderNo,
		Lines: []service.SplitLine{
			{AccountNo: "merchant_available:M001", Amount: 8000},
			{AccountNo: "platform_revenue", Amount: 2000},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if split.Status != "SUCCESS" {
		t.Fatalf("unexpected split status: %s", split.Status)
	}
	err = app.Store.View(ctx, func(tx *repository.Tx) error {
		if len(tx.State.SplitDetails) != 2 {
			t.Fatalf("expected two split details, got %d", len(tx.State.SplitDetails))
		}
		if len(tx.State.SettlementDetails) != 5 {
			t.Fatalf("expected payment ledger plus split ledger, got %d entries", len(tx.State.SettlementDetails))
		}
		if tx.State.AccountBalances["merchant_pending:M001"] != 0 {
			t.Fatalf("merchant pending should be cleared by split, got %d", tx.State.AccountBalances["merchant_pending:M001"])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func paidOrder(t *testing.T, ctx context.Context) (*service.App, string) {
	t.Helper()
	app := service.NewApp()
	_, err := app.Payment.CreateBusinessOrder(ctx, service.CreateBusinessOrderRequest{
		BusinessOrderNo: "BIZ001",
		MerchantID:      "M001",
		Amount:          10000,
		Currency:        "CNY",
	})
	if err != nil {
		t.Fatal(err)
	}
	payment, err := app.Payment.CreatePayment(ctx, service.CreatePaymentRequest{
		BusinessOrderNo: "BIZ001",
		MerchantID:      "M001",
		Amount:          10000,
		Currency:        "CNY",
		Channel:         "FAKE",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Payment.MarkPaymentSuccess(ctx, payment.PayOrder.PayOrderNo, "test"); err != nil {
		t.Fatal(err)
	}
	return app, payment.PayOrder.PayOrderNo
}
