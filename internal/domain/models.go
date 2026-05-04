package domain

import "time"

type BusinessOrder struct {
	BusinessOrderNo string              `json:"business_order_no"`
	MerchantID      string              `json:"merchant_id"`
	Amount          int64               `json:"amount"`
	Currency        string              `json:"currency"`
	Status          BusinessOrderStatus `json:"status"`
	PaidPayOrderNo  string              `json:"paid_pay_order_no,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
	UpdatedAt       time.Time           `json:"updated_at"`
}

type PayOrder struct {
	PayOrderNo            string          `json:"pay_order_no"`
	BusinessOrderNo       string          `json:"business_order_no"`
	MerchantID            string          `json:"merchant_id"`
	PayAmount             int64           `json:"pay_amount"`
	PaidAmount            int64           `json:"paid_amount"`
	AvailableRefundAmount int64           `json:"available_refund_amount"`
	RefundFrozenAmount    int64           `json:"refund_frozen_amount"`
	RefundedAmount        int64           `json:"refunded_amount"`
	Currency              string          `json:"currency"`
	Channel               string          `json:"channel"`
	ChannelOrderNo        string          `json:"channel_order_no,omitempty"`
	PayStatus             PayStatus       `json:"pay_status"`
	ControlStatus         ControlStatus   `json:"control_status"`
	ExceptionStatus       ExceptionStatus `json:"exception_status"`
	ExpireAt              time.Time       `json:"expire_at"`
	Version               int64           `json:"version"`
	CreatedAt             time.Time       `json:"created_at"`
	UpdatedAt             time.Time       `json:"updated_at"`
	PaidAt                *time.Time      `json:"paid_at,omitempty"`
}

type RefundOrder struct {
	RefundOrderNo  string       `json:"refund_order_no"`
	PayOrderNo     string       `json:"pay_order_no"`
	RefundRequestNo string      `json:"refund_request_no"`
	RefundAmount   int64        `json:"refund_amount"`
	RefundStatus   RefundStatus `json:"refund_status"`
	ChannelRefundNo string      `json:"channel_refund_no,omitempty"`
	Reason         string       `json:"reason,omitempty"`
	Version        int64         `json:"version"`
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
	SuccessAt      *time.Time   `json:"success_at,omitempty"`
}

type StateLog struct {
	AggregateType string    `json:"aggregate_type"`
	AggregateID   string    `json:"aggregate_id"`
	From          string    `json:"from"`
	To            string    `json:"to"`
	Reason        string    `json:"reason"`
	CreatedAt     time.Time `json:"created_at"`
}

type ChannelPayment struct {
	ChannelOrderNo string    `json:"channel_order_no"`
	PayOrderNo     string    `json:"pay_order_no"`
	Amount         int64     `json:"amount"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type ChannelRefund struct {
	ChannelRefundNo string    `json:"channel_refund_no"`
	RefundOrderNo   string    `json:"refund_order_no"`
	Amount          int64     `json:"amount"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type OutboxEvent struct {
	EventID       string       `json:"event_id"`
	AggregateType string      `json:"aggregate_type"`
	AggregateID   string      `json:"aggregate_id"`
	EventType      string      `json:"event_type"`
	Topic          string      `json:"topic"`
	PartitionKey   string      `json:"partition_key"`
	Payload        any         `json:"payload"`
	Status         OutboxStatus `json:"status"`
	RetryCount     int         `json:"retry_count"`
	NextRetryAt    time.Time   `json:"next_retry_at"`
	CreatedAt      time.Time   `json:"created_at"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

type CompensationTask struct {
	TaskID      string             `json:"task_id"`
	TaskType    string             `json:"task_type"`
	BizType     string             `json:"biz_type"`
	BizID       string             `json:"biz_id"`
	Payload     map[string]any     `json:"payload,omitempty"`
	Status      CompensationStatus `json:"status"`
	RetryCount  int                `json:"retry_count"`
	MaxRetries  int                `json:"max_retries"`
	NextRetryAt time.Time          `json:"next_retry_at"`
	LastError   string             `json:"last_error,omitempty"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
}

type SplitOrder struct {
	SplitOrderNo string    `json:"split_order_no"`
	PayOrderNo   string    `json:"pay_order_no"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
}

type SplitDetail struct {
	SplitOrderNo string `json:"split_order_no"`
	AccountNo    string `json:"account_no"`
	Amount       int64  `json:"amount"`
}

type SettlementDetail struct {
	SettlementNo string    `json:"settlement_no"`
	SourceType   string    `json:"source_type"`
	SourceID     string    `json:"source_id"`
	AccountNo    string    `json:"account_no"`
	Direction    string    `json:"direction"`
	Amount       int64     `json:"amount"`
	SignedAmount int64     `json:"signed_amount"`
	CreatedAt    time.Time `json:"created_at"`
}

type AuditEvent struct {
	AuditID   string    `json:"audit_id"`
	Type      string    `json:"type"`
	Data      any       `json:"data"`
	CreatedAt time.Time `json:"created_at"`
}
