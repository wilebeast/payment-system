package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	_ "github.com/lib/pq"

	"payment-system/internal/domain"
)

type PostgresStore struct {
	db *sql.DB
}

func OpenPostgres(ctx context.Context, databaseURL string) (*PostgresStore, error) {
	db, err := sql.Open("postgres", databaseURL)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(25)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &PostgresStore{db: db}, nil
}

func (s *PostgresStore) Close() error {
	return s.db.Close()
}

func (s *PostgresStore) View(ctx context.Context, fn func(*Tx) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state, err := loadState(ctx, tx)
	if err != nil {
		return err
	}
	if err := fn(&Tx{State: state}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) Update(ctx context.Context, fn func(*Tx) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state, err := loadState(ctx, tx)
	if err != nil {
		return err
	}
	if err := fn(&Tx{State: state}); err != nil {
		return err
	}
	if err := persistState(ctx, tx, state); err != nil {
		return err
	}
	return tx.Commit()
}

func MigratePostgres(ctx context.Context, db *sql.DB) error {
	for _, stmt := range postgresDDL {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *PostgresStore) Migrate(ctx context.Context) error {
	return MigratePostgres(ctx, s.db)
}

func loadState(ctx context.Context, tx *sql.Tx) (*State, error) {
	state := NewState()
	if err := loadMap(ctx, tx, "business_order", func(v domain.BusinessOrder) { state.BusinessOrders[v.BusinessOrderNo] = &v }); err != nil {
		return nil, err
	}
	if err := loadMap(ctx, tx, "pay_order", func(v domain.PayOrder) { state.PayOrders[v.PayOrderNo] = &v }); err != nil {
		return nil, err
	}
	if err := loadSlice(ctx, tx, "pay_order_state_log", func(v domain.StateLog) { state.PayOrderStateLogs = append(state.PayOrderStateLogs, v) }); err != nil {
		return nil, err
	}
	if err := loadMap(ctx, tx, "channel_payment", func(v domain.ChannelPayment) { state.ChannelPayments[v.ChannelOrderNo] = &v }); err != nil {
		return nil, err
	}
	if err := loadMap(ctx, tx, "channel_refund", func(v domain.ChannelRefund) { state.ChannelRefunds[v.ChannelRefundNo] = &v }); err != nil {
		return nil, err
	}
	if err := loadMap(ctx, tx, "refund_order", func(v domain.RefundOrder) {
		state.RefundOrders[v.RefundOrderNo] = &v
		state.RefundRequestIndex[v.RefundRequestNo] = v.RefundOrderNo
	}); err != nil {
		return nil, err
	}
	if err := loadMap(ctx, tx, "split_order", func(v domain.SplitOrder) { state.SplitOrders[v.SplitOrderNo] = &v }); err != nil {
		return nil, err
	}
	if err := loadSlice(ctx, tx, "split_detail", func(v domain.SplitDetail) { state.SplitDetails = append(state.SplitDetails, v) }); err != nil {
		return nil, err
	}
	if err := loadSlice(ctx, tx, "settlement_detail", func(v domain.SettlementDetail) { state.SettlementDetails = append(state.SettlementDetails, v) }); err != nil {
		return nil, err
	}
	if err := loadBalances(ctx, tx, state); err != nil {
		return nil, err
	}
	if err := loadMap(ctx, tx, "outbox_event", func(v domain.OutboxEvent) { state.OutboxEvents[v.EventID] = &v }); err != nil {
		return nil, err
	}
	if err := loadMap(ctx, tx, "pay_compensation_task", func(v domain.CompensationTask) { state.CompensationTasks[v.TaskID] = &v }); err != nil {
		return nil, err
	}
	if err := loadSlice(ctx, tx, "audit_event", func(v domain.AuditEvent) { state.AuditEvents = append(state.AuditEvents, v) }); err != nil {
		return nil, err
	}
	return state, nil
}

func loadMap[T any](ctx context.Context, tx *sql.Tx, table string, put func(T)) error {
	rows, err := tx.QueryContext(ctx, "SELECT data FROM "+table)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var value T
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		put(value)
	}
	return rows.Err()
}

func loadSlice[T any](ctx context.Context, tx *sql.Tx, table string, appendValue func(T)) error {
	rows, err := tx.QueryContext(ctx, "SELECT data FROM "+table+" ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var value T
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		appendValue(value)
	}
	return rows.Err()
}

func loadBalances(ctx context.Context, tx *sql.Tx, state *State) error {
	rows, err := tx.QueryContext(ctx, "SELECT account_no, balance FROM account_balance")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var accountNo string
		var balance int64
		if err := rows.Scan(&accountNo, &balance); err != nil {
			return err
		}
		state.AccountBalances[accountNo] = balance
	}
	return rows.Err()
}

func persistState(ctx context.Context, tx *sql.Tx, state *State) error {
	for _, table := range []string{
		"audit_event", "pay_compensation_task", "outbox_event", "account_balance", "settlement_detail",
		"split_detail", "split_order", "refund_order", "channel_refund", "channel_payment",
		"pay_order_state_log", "pay_order", "business_order",
	} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return err
		}
	}
	for _, v := range state.BusinessOrders {
		if err := insertBusinessOrder(ctx, tx, v); err != nil {
			return err
		}
	}
	for _, v := range state.PayOrders {
		if err := insertPayOrder(ctx, tx, v); err != nil {
			return err
		}
	}
	for _, v := range state.PayOrderStateLogs {
		if err := insertJSON(ctx, tx, "pay_order_state_log", v); err != nil {
			return err
		}
	}
	for _, v := range state.ChannelPayments {
		if err := insertJSONKey(ctx, tx, "channel_payment", "channel_order_no", v.ChannelOrderNo, v); err != nil {
			return err
		}
	}
	for _, v := range state.ChannelRefunds {
		if err := insertJSONKey(ctx, tx, "channel_refund", "channel_refund_no", v.ChannelRefundNo, v); err != nil {
			return err
		}
	}
	for _, v := range state.RefundOrders {
		if err := insertRefundOrder(ctx, tx, v); err != nil {
			return err
		}
	}
	for _, v := range state.SplitOrders {
		if err := insertJSONKey(ctx, tx, "split_order", "split_order_no", v.SplitOrderNo, v); err != nil {
			return err
		}
	}
	for _, v := range state.SplitDetails {
		if err := insertJSON(ctx, tx, "split_detail", v); err != nil {
			return err
		}
	}
	for _, v := range state.SettlementDetails {
		if err := insertJSON(ctx, tx, "settlement_detail", v); err != nil {
			return err
		}
	}
	for accountNo, balance := range state.AccountBalances {
		if _, err := tx.ExecContext(ctx, "INSERT INTO account_balance(account_no, balance) VALUES($1, $2)", accountNo, balance); err != nil {
			return err
		}
	}
	for _, v := range state.OutboxEvents {
		if err := insertOutboxEvent(ctx, tx, v); err != nil {
			return err
		}
	}
	for _, v := range state.CompensationTasks {
		if err := insertCompensationTask(ctx, tx, v); err != nil {
			return err
		}
	}
	for _, v := range state.AuditEvents {
		if err := insertJSONKey(ctx, tx, "audit_event", "audit_id", v.AuditID, v); err != nil {
			return err
		}
	}
	return nil
}

func insertBusinessOrder(ctx context.Context, tx *sql.Tx, v *domain.BusinessOrder) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO business_order(business_order_no, merchant_id, status, amount, currency, data) VALUES($1,$2,$3,$4,$5,$6)`,
		v.BusinessOrderNo, v.MerchantID, string(v.Status), v.Amount.MinorUnits(), v.Amount.Currency(), raw)
	return err
}

func insertPayOrder(ctx context.Context, tx *sql.Tx, v *domain.PayOrder) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO pay_order(pay_order_no, business_order_no, merchant_id, channel_order_no, pay_status, control_status, exception_status, pay_amount, refunded_amount, refund_frozen_amount, currency, data) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		v.PayOrderNo, v.BusinessOrderNo, v.MerchantID, nullString(v.ChannelOrderNo), string(v.PayStatus), string(v.ControlStatus), string(v.ExceptionStatus), v.PayAmount.MinorUnits(), v.RefundedAmount.MinorUnits(), v.RefundFrozenAmount.MinorUnits(), v.PayAmount.Currency(), raw)
	return err
}

func insertRefundOrder(ctx context.Context, tx *sql.Tx, v *domain.RefundOrder) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO refund_order(refund_order_no, pay_order_no, refund_request_no, channel_refund_no, refund_status, refund_amount, currency, data) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
		v.RefundOrderNo, v.PayOrderNo, v.RefundRequestNo, nullString(v.ChannelRefundNo), string(v.RefundStatus), v.RefundAmount.MinorUnits(), v.RefundAmount.Currency(), raw)
	return err
}

func insertOutboxEvent(ctx context.Context, tx *sql.Tx, v *domain.OutboxEvent) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO outbox_event(event_id, aggregate_type, aggregate_id, event_type, topic, partition_key, status, retry_count, next_retry_at, data) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		v.EventID, v.AggregateType, v.AggregateID, v.EventType, v.Topic, v.PartitionKey, string(v.Status), v.RetryCount, v.NextRetryAt, raw)
	return err
}

func insertCompensationTask(ctx context.Context, tx *sql.Tx, v *domain.CompensationTask) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO pay_compensation_task(task_id, task_type, biz_type, biz_id, status, retry_count, next_retry_at, data) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
		v.TaskID, v.TaskType, v.BizType, v.BizID, string(v.Status), v.RetryCount, v.NextRetryAt, raw)
	return err
}

func insertJSONKey(ctx context.Context, tx *sql.Tx, table, column, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO "+table+"("+column+", data) VALUES($1,$2)", key, raw)
	return err
}

func insertJSON(ctx context.Context, tx *sql.Tx, table string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO "+table+"(data) VALUES($1)", raw)
	return err
}

func nullString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

var postgresDDL = []string{
	`CREATE TABLE IF NOT EXISTS business_order (
		business_order_no TEXT PRIMARY KEY,
		merchant_id TEXT NOT NULL,
		status TEXT NOT NULL,
		amount BIGINT NOT NULL,
		currency TEXT NOT NULL,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE TABLE IF NOT EXISTS pay_order (
		pay_order_no TEXT PRIMARY KEY,
		business_order_no TEXT NOT NULL REFERENCES business_order(business_order_no),
		merchant_id TEXT NOT NULL,
		channel_order_no TEXT UNIQUE,
		pay_status TEXT NOT NULL,
		control_status TEXT NOT NULL,
		exception_status TEXT NOT NULL,
		pay_amount BIGINT NOT NULL,
		refunded_amount BIGINT NOT NULL,
		refund_frozen_amount BIGINT NOT NULL,
		currency TEXT NOT NULL,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`ALTER TABLE pay_order ADD COLUMN IF NOT EXISTS currency TEXT NOT NULL DEFAULT 'CNY'`,
	`CREATE INDEX IF NOT EXISTS idx_pay_order_business_order ON pay_order(business_order_no)`,
	`CREATE INDEX IF NOT EXISTS idx_pay_order_status ON pay_order(pay_status)`,
	`CREATE TABLE IF NOT EXISTS pay_order_state_log (
		id BIGSERIAL PRIMARY KEY,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE TABLE IF NOT EXISTS channel_payment (
		channel_order_no TEXT PRIMARY KEY,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE TABLE IF NOT EXISTS channel_refund (
		channel_refund_no TEXT PRIMARY KEY,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE TABLE IF NOT EXISTS refund_order (
		refund_order_no TEXT PRIMARY KEY,
		pay_order_no TEXT NOT NULL REFERENCES pay_order(pay_order_no),
		refund_request_no TEXT NOT NULL UNIQUE,
		channel_refund_no TEXT UNIQUE,
		refund_status TEXT NOT NULL,
		refund_amount BIGINT NOT NULL,
		currency TEXT NOT NULL,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`ALTER TABLE refund_order ADD COLUMN IF NOT EXISTS currency TEXT NOT NULL DEFAULT 'CNY'`,
	`CREATE INDEX IF NOT EXISTS idx_refund_order_pay_order ON refund_order(pay_order_no)`,
	`CREATE TABLE IF NOT EXISTS split_order (
		split_order_no TEXT PRIMARY KEY,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE TABLE IF NOT EXISTS split_detail (
		id BIGSERIAL PRIMARY KEY,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE TABLE IF NOT EXISTS settlement_detail (
		id BIGSERIAL PRIMARY KEY,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE TABLE IF NOT EXISTS account_balance (
		account_no TEXT PRIMARY KEY,
		balance BIGINT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS outbox_event (
		event_id TEXT PRIMARY KEY,
		aggregate_type TEXT NOT NULL,
		aggregate_id TEXT NOT NULL,
		event_type TEXT NOT NULL,
		topic TEXT NOT NULL,
		partition_key TEXT NOT NULL,
		status TEXT NOT NULL,
		retry_count INT NOT NULL,
		next_retry_at TIMESTAMPTZ NOT NULL,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE INDEX IF NOT EXISTS idx_outbox_status_retry ON outbox_event(status, next_retry_at)`,
	`CREATE TABLE IF NOT EXISTS pay_compensation_task (
		task_id TEXT PRIMARY KEY,
		task_type TEXT NOT NULL,
		biz_type TEXT NOT NULL,
		biz_id TEXT NOT NULL,
		status TEXT NOT NULL,
		retry_count INT NOT NULL,
		next_retry_at TIMESTAMPTZ NOT NULL,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE INDEX IF NOT EXISTS idx_compensation_status_retry ON pay_compensation_task(status, next_retry_at)`,
	`CREATE TABLE IF NOT EXISTS audit_event (
		id BIGSERIAL,
		audit_id TEXT PRIMARY KEY,
		data JSONB NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
}
