# Payment System Reference Implementation

Go implementation based on `docs/payment_system_tech_solution.md`.

The code models the core architecture from the solution document:

- `business_order` to `pay_order` as `1:N`
- payment, close, callback, and refund state machines
- available/frozen/committed refund amounts to prevent over-refund
- append-only ledger entries with double-entry balancing
- Outbox Pattern for reliable events
- payment-owned compensation task creation, with compensation workers executing tasks
- fake channel adapter for local simulation
- audit events for state transitions and financial actions

## Run In Memory

```bash
go test ./...
go run ./cmd/payment-server
```

The server listens on `http://127.0.0.1:8080`.

## Run With PostgreSQL And Kafka

Start infrastructure:

```bash
docker compose up -d
```

Run the service with durable SQL persistence and Kafka outbox publishing:

```bash
export DATABASE_URL='postgres://payment:payment@127.0.0.1:5432/payment?sslmode=disable'
export KAFKA_BROKERS='127.0.0.1:9092'
export AUTO_MIGRATE=true
go run ./cmd/payment-server
```

Runtime modes:

- `STORE=memory`: in-memory store, useful for tests and quick demos.
- `DATABASE_URL=...`: enables PostgreSQL store automatically.
- `KAFKA_BROKERS=host:port`: enables Kafka publishing from the persisted outbox.

The payment write path remains database-local: payment/refund/ledger state changes write `outbox_event` in the same SQL transaction. Kafka delivery happens asynchronously through `POST /outbox/relay`, which publishes the event and then marks it `SENT`.

## Example

```bash
curl -X POST http://127.0.0.1:8080/business-orders \
  -H 'content-type: application/json' \
  -d '{"business_order_no":"BIZ001","merchant_id":"M001","amount":10000,"currency":"CNY"}'

curl -X POST http://127.0.0.1:8080/payments \
  -H 'content-type: application/json' \
  -d '{"business_order_no":"BIZ001","merchant_id":"M001","amount":10000,"currency":"CNY","channel":"FAKE"}'
```
