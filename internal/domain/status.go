package domain

type BusinessOrderStatus string

const (
	BusinessOrderCreated  BusinessOrderStatus = "CREATED"
	BusinessOrderPaid     BusinessOrderStatus = "PAID"
	BusinessOrderClosed   BusinessOrderStatus = "CLOSED"
	BusinessOrderCanceled BusinessOrderStatus = "CANCELED"
)

type PayStatus string

const (
	PayInit       PayStatus = "INIT"
	PayProcessing PayStatus = "PROCESSING"
	PaySuccess    PayStatus = "SUCCESS"
	PayClosing    PayStatus = "CLOSING"
	PayClosed     PayStatus = "CLOSED"
	PayFailed     PayStatus = "FAILED"
	PayUnknown    PayStatus = "UNKNOWN"
)

type ControlStatus string

const (
	ControlNone           ControlStatus = "NONE"
	ControlCloseRequested ControlStatus = "CLOSE_REQUESTED"
	ControlCloseConfirmed ControlStatus = "CLOSE_CONFIRMED"
	ControlCloseRejected  ControlStatus = "CLOSE_REJECTED"
	ControlCloseAccepted  ControlStatus = "CLOSE_ACCEPTED"
)

type ExceptionStatus string

const (
	ExceptionNone             ExceptionStatus = "NONE"
	ExceptionSuccessAfterClose ExceptionStatus = "SUCCESS_AFTER_CLOSE"
	ExceptionCloseAfterSuccess ExceptionStatus = "CLOSE_AFTER_SUCCESS"
	ExceptionRefundBeforePay  ExceptionStatus = "REFUND_BEFORE_SUCCESS"
)

type RefundStatus string

const (
	RefundInit         RefundStatus = "INIT"
	RefundProcessing   RefundStatus = "PROCESSING"
	RefundSuccess      RefundStatus = "SUCCESS"
	RefundFailed       RefundStatus = "FAILED"
	RefundUnknown      RefundStatus = "UNKNOWN"
	RefundManualReview RefundStatus = "MANUAL_REVIEW"
)

type OutboxStatus string

const (
	OutboxNew     OutboxStatus = "NEW"
	OutboxSending OutboxStatus = "SENDING"
	OutboxSent    OutboxStatus = "SENT"
	OutboxFailed  OutboxStatus = "FAILED"
	OutboxDead    OutboxStatus = "DEAD"
)

type CompensationStatus string

const (
	CompensationNew        CompensationStatus = "NEW"
	CompensationProcessing CompensationStatus = "PROCESSING"
	CompensationSuccess    CompensationStatus = "SUCCESS"
	CompensationRetry      CompensationStatus = "RETRY"
	CompensationDead       CompensationStatus = "DEAD"
)
