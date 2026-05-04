# Payment System Technical Solution

Source: `docs/支付_交易架构师终极模拟面试（30题）.docx`

## 1. Purpose

Design a production-grade payment platform that supports payment attempts, refunds, split settlement, ledger accounting, channel integration, compensation, reconciliation, idempotent event delivery, and audit-grade observability.

This document intentionally keeps the payment-system-relevant points from the interview document and excludes generic runtime, gateway, and infrastructure trivia that does not directly shape the payment solution.

## 2. Scope And Assumptions

### In Scope

- Create and manage payment orders.
- Support one business order with multiple payment attempts.
- Integrate with multiple external payment channels through a unified adapter layer.
- Handle callbacks, active query, timeout close, duplicate events, and out-of-order events.
- Support full refund and multiple partial refunds without over-refund.
- Support split rules and settlement ledger entries.
- Use append-only ledger and compensation entries.
- Use Outbox Pattern for reliable domain events.
- Provide reconciliation, compensation tasks, manual review, and audit tracing.

### Out Of Scope

- User-facing checkout UI.
- Merchant onboarding/KYC.
- Risk control and anti-fraud scoring.
- PCI card vaulting and card tokenization.
- Bank clearing file format details.
- Tax invoice, coupon, and promotion engines.

## 3. High-Level Architecture

```mermaid
flowchart LR
    Client["Client / Business System"] --> Order["Business Order Service"]
    Order --> Pay["Payment Service"]
    Pay --> Channel["Channel Adapter Service"]
    Channel --> PSP["WeChat / Alipay / Bank / PSP"]

    Pay --> Refund["Refund Service"]
    Pay --> Split["Split Service"]
    Split --> Ledger["Ledger / Settlement Service"]
    Refund --> Ledger

    Pay --> Outbox["Outbox Event Table"]
    Refund --> Outbox
    Ledger --> Outbox
    Outbox --> Relay["Outbox Relay"]
    Relay --> MQ["MQ / Kafka"]
    MQ --> Notify["Notification / Fulfillment Consumers"]

    Channel --> Callback["Callback Handler"]
    Callback --> Pay
    Callback --> Refund

    Comp["Compensation Tasks"] --> Pay
    Comp --> Refund
    Comp --> Channel
    Recon["Reconciliation"] --> Pay
    Recon --> Refund
    Recon --> Ledger
```

## 4. Service Boundaries

| Service | Core Responsibility | Core Tables |
| --- | --- | --- |
| Business Order Service | Owns purchase intent and fulfillment state. Does not own channel payment facts. | `business_order` |
| Payment Service | Owns payment attempt lifecycle, payment state machine, channel prepay/request records, and callback processing. | `pay_order`, `pay_order_state_log`, `pay_channel_request_log`, `pay_channel_callback` |
| Refund Service | Owns refund request lifecycle, refund state machine, partial refund control, and refund callback processing. | `refund_order`, `refund_split_detail` |
| Split Service | Owns order-level split rules and immutable split result snapshots. | `split_order`, `split_detail` |
| Ledger / Settlement Service | Owns account-level money movement, account balances, and append-only accounting entries. | `settlement_detail`, `account_balance` |
| Channel Adapter Service | Hides channel protocol differences: signing, verification, request mapping, error-code normalization, timeout and retry policies. | `channel_config`, `channel_request_log` |
| Compensation Service | Closes abnormal states through active query, close order, retry notification, retry refund, and reconciliation repair. | `pay_compensation_task` |
| Audit / Observability | Records technical traces, structured logs, metrics, and append-only business audit events. | `audit_event`, trace/log/metric stores |

Design principle: do not split services by tables alone. Split by domain facts: payment fact, refund fact, split rule, ledger movement, compensation intent, and channel protocol.

## 5. Core Domain Model

### 5.1 Business Order And Payment Order

`business_order` and `pay_order` are `1:N`.

- `business_order` means "what the user wants to buy".
- `pay_order` means "one payment attempt".
- A user may fail payment, switch channel, timeout, or retry after a channel/network exception.
- Only one successful `pay_order` may advance one `business_order` to `PAID`.

Example:

| business_order_no | pay_order_no | channel | status |
| --- | --- | --- | --- |
| `BIZ001` | `PAY001` | WeChat | `FAILED` |
| `BIZ001` | `PAY002` | Alipay | `CLOSED` |
| `BIZ001` | `PAY003` | BankCard | `SUCCESS` |

Business-side fulfillment must be idempotent on `business_order_no` and final payment success event.

### 5.2 Payment Order Fields

Key fields:

- `pay_order_no`
- `business_order_no`
- `merchant_id`
- `pay_amount`
- `paid_amount`
- `available_refund_amount`
- `refund_frozen_amount`
- `refunded_amount`
- `pay_status`
- `control_status`
- `exception_status`
- `channel`
- `channel_order_no`
- `expire_at`
- `version`

### 5.3 Refund Order Fields

Key fields:

- `refund_order_no`
- `pay_order_no`
- `refund_request_no`
- `refund_amount`
- `refund_status`
- `channel_refund_no`
- `reason`
- `retry_count`
- `success_at`
- `version`

Constraints:

- `UNIQUE(refund_request_no)` for request idempotency.
- `UNIQUE(channel, channel_refund_no)` when channel refund number is available.
- Refund amount cannot exceed available refundable amount.

## 6. State Machine Design

### 6.1 Separate Facts From Intent

Out-of-order `SUCCESS`, `CLOSE`, and `REFUND` must not be modeled as one field overwriting another.

Use separate dimensions:

- `pay_status`: payment fund fact.
- `refund_status`: refund fund fact.
- `control_status`: local control intent, such as close requested.
- `exception_status`: abnormal conflict that needs compensation or review.

Principles:

- `SUCCESS` is a fund fact. It must be recorded once the channel confirms money was paid.
- `REFUND` is a refund fact. It must be recorded once the channel confirms money was refunded.
- `CLOSE` is a control intent. It must never erase a successful payment fact.

### 6.2 Payment Status

Recommended states:

```text
INIT -> PROCESSING -> SUCCESS
INIT -> PROCESSING -> CLOSED
INIT -> PROCESSING -> FAILED
PROCESSING -> CLOSING -> CLOSED
SUCCESS -> REFUNDING -> REFUNDED / PARTIAL_REFUNDED
PROCESSING -> UNKNOWN -> MANUAL_REVIEW
```

Use conditional updates for state transitions:

```sql
UPDATE pay_order
SET pay_status = 'SUCCESS',
    paid_at = NOW(),
    version = version + 1
WHERE pay_order_no = ?
  AND pay_status IN ('INIT', 'PROCESSING', 'CLOSING', 'UNKNOWN');
```

### 6.3 Out-Of-Order Handling

| Event Order | Handling |
| --- | --- |
| `SUCCESS` then `CLOSE` | Keep `pay_status=SUCCESS`. If business can still fulfill, reject close. If business already closed, create refund compensation. |
| `CLOSE` then `SUCCESS` | Record `SUCCESS`; set `exception_status=SUCCESS_AFTER_CLOSE`; if business cannot fulfill, trigger refund. |
| `REFUND` before local success | Record refund event or create compensation refund order; later reconcile with payment success. Do not discard refund fact. |
| Callback and active query both return success | Use conditional update so only one transition produces ledger/event side effects. |

## 7. Refund And Over-Refund Prevention

### 7.1 Use Available / Frozen / Committed Amounts

Refund fields should express state semantics:

- `available_refund_amount`: amount still allowed to refund.
- `refund_frozen_amount`: amount currently in refund processing.
- `refunded_amount`: amount already refunded successfully.

Do not increase `refunded_amount` at refund request time. It is a committed fact and should change only after final channel success.

### 7.2 Refund Creation Transaction

Refund creation must happen before calling the external channel.

```sql
BEGIN;

INSERT INTO refund_order (
    refund_order_no,
    pay_order_no,
    refund_request_no,
    refund_amount,
    refund_status,
    created_at,
    updated_at
) VALUES (?, ?, ?, ?, 'INIT', NOW(), NOW());

UPDATE pay_order
SET available_refund_amount = available_refund_amount - ?,
    refund_frozen_amount = refund_frozen_amount + ?,
    updated_at = NOW()
WHERE pay_order_no = ?
  AND available_refund_amount >= ?;

INSERT INTO outbox_event (
    event_id,
    aggregate_type,
    aggregate_id,
    event_type,
    topic,
    partition_key,
    payload,
    status,
    created_at,
    updated_at
) VALUES (?, 'REFUND_ORDER', ?, 'REFUND_REQUEST_CREATED', 'refund-events', ?, ?, 'NEW', NOW(), NOW());

COMMIT;
```

If any step fails, rollback and do not call the channel.

### 7.3 Refund Finalization

On channel refund success:

```sql
BEGIN;

UPDATE refund_order
SET refund_status = 'SUCCESS',
    success_at = NOW(),
    updated_at = NOW()
WHERE refund_order_no = ?
  AND refund_status IN ('INIT', 'PROCESSING', 'UNKNOWN');

UPDATE pay_order
SET refund_frozen_amount = refund_frozen_amount - ?,
    refunded_amount = refunded_amount + ?,
    updated_at = NOW()
WHERE pay_order_no = ?;

INSERT INTO outbox_event (... 'REFUND_SUCCESS' ...);

COMMIT;
```

On final channel refund failure:

```sql
UPDATE pay_order
SET refund_frozen_amount = refund_frozen_amount - ?,
    available_refund_amount = available_refund_amount + ?
WHERE pay_order_no = ?;
```

## 8. Split And Ledger Design

### 8.1 Split Order Versus Settlement Detail

`split_order` and `settlement_detail` must be separate.

| Model | Domain View | Meaning | Mutability |
| --- | --- | --- | --- |
| `split_order` | Order domain | Why this order amount is allocated this way. | Can be regenerated before settlement finalization. |
| `settlement_detail` | Ledger domain | How money moved between accounts. | Append-only; never update/delete. |

`split_order` explains `why`; `settlement_detail` records `how`.

### 8.2 Append-Only Ledger

Ledger entries represent financial facts. They must be insert-only.

Reasons:

- Financial facts cannot be overwritten.
- Account balance can be rebuilt by replaying entries.
- Audit can trace payment, split, refund, and settlement chain.
- Distributed compensation is explicit through reverse entries.
- Double-entry accounting can guarantee debit-credit balance.

Correction pattern:

```text
Original:     merchant_A +80
Correction:   merchant_A -80
```

Do not use:

```sql
UPDATE settlement_detail SET amount = 0 WHERE settlement_no = ?;
```

### 8.3 Double-Entry Accounting

For every money movement, create balanced debit and credit entries in one ledger transaction.

Example payment:

| account | direction | amount |
| --- | --- | --- |
| user_cash | debit | 100 |
| merchant_pending | credit | 80 |
| platform_revenue | credit | 20 |

Invariant:

```text
sum(debit) = sum(credit)
```

## 9. Channel Integration

### 9.1 Adapter Responsibilities

The Channel Adapter Service owns:

- Request/response mapping.
- Signing and signature verification.
- Channel error-code normalization.
- Idempotent external request number generation.
- Timeout and retry policy.
- Callback authentication and replay protection.
- Channel request/response logs.

Payment core should not contain WeChat, Alipay, bank, or PSP-specific protocol logic.

### 9.2 Callback Is Not The Only Source Of Truth

External callbacks can be lost, delayed, duplicated, or arrive out of order.

The platform must support:

- Passive callback.
- Active query.
- Scheduled compensation.
- Timeout close.
- T+1 reconciliation.
- Manual review for long-term unknown cases.

Payment timeout:

- Query shortly after timeout.
- Attempt channel close after payment validity window.
- If success arrives after close, record success and trigger fulfillment or refund compensation.

Refund timeout:

- Do not mark final failure too early.
- Keep `PROCESSING`, then `UNKNOWN`, then `MANUAL_REVIEW` if the channel result remains unclear.

## 10. Reliable Events And MQ

### 10.1 Outbox Pattern

Do not design DB commit and MQ send as two naked operations.

Correct approach:

- In one local DB transaction, update business state and insert `outbox_event`.
- After commit, Outbox Relay sends MQ asynchronously.
- On success, mark event `SENT`.
- On failure, increment retry count and retry later.

This guarantees that if payment state changes, the event to notify downstream systems is durably recorded.

### 10.2 Outbox Table

Suggested fields:

- `event_id`
- `aggregate_type`
- `aggregate_id`
- `event_type`
- `topic`
- `partition_key`
- `payload`
- `status`: `NEW`, `SENDING`, `SENT`, `FAILED`, `DEAD`
- `retry_count`
- `next_retry_at`
- `created_at`
- `updated_at`

### 10.3 Consumer Idempotency

MQ duplicate delivery is normal.

Consumers must be idempotent by:

- `event_id` processed table.
- Business unique key.
- Conditional state transition.
- Version/CAS.
- Absolute update instead of repeated relative update when possible.

Kafka exactly-once should be treated narrowly: it helps Kafka consume-transform-produce pipelines, but it does not make MySQL plus Kafka plus external channel calls globally exactly-once.

## 11. Database Consistency

### 11.1 Transaction Boundaries

Use local transactions for each aggregate boundary:

- Payment state update + payment state log + outbox event.
- Refund order creation + refund amount freeze + outbox event.
- Refund final success + frozen release + committed refund increment + outbox event.
- Ledger entries + balance update + outbox event.

Avoid distributed transactions with external channels. Use state machines, outbox, idempotency, compensation, and reconciliation.

### 11.2 Idempotent SQL

Use conditional state transitions:

```sql
UPDATE pay_order
SET pay_status = 'SUCCESS'
WHERE pay_order_no = ?
  AND pay_status IN ('INIT', 'PROCESSING', 'UNKNOWN');
```

Use amount constraints:

```sql
UPDATE pay_order
SET available_refund_amount = available_refund_amount - ?,
    refund_frozen_amount = refund_frozen_amount + ?
WHERE pay_order_no = ?
  AND available_refund_amount >= ?;
```

Use optimistic version when concurrent updates are broad:

```sql
UPDATE pay_order
SET pay_status = ?, version = version + 1
WHERE pay_order_no = ?
  AND version = ?;
```

### 11.3 MySQL Locking Notes

Relevant database points from the source document:

- InnoDB RR uses snapshot read for ordinary `SELECT`.
- Current reads such as `UPDATE`, `SELECT ... FOR UPDATE`, and `DELETE` use record locks, gap locks, or next-key locks depending on index and query shape.
- Payment/refund updates must hit indexed unique keys to avoid unnecessary gap locking and table-wide contention.
- Do not depend on Redis locks for financial constraints. Prefer DB conditional updates as the source of truth.

## 12. Redis Usage

Redis can be used for:

- Idempotency cache as an acceleration layer.
- Rate limiting.
- Short-lived callback replay protection.
- Hot configuration cache.
- Compensation task throttling.

Redis must not be the only authority for:

- Refund amount constraints.
- Ledger balance correctness.
- Final payment/refund state.

Redis distributed locks are risky because TTL expiration, wrong unlock ownership, failover, and long-running business logic can break mutual exclusion. If used, they must be advisory only and backed by DB constraints.

## 13. Compensation And Reconciliation

### 13.1 Compensation Tasks

Compensation service scans abnormal or stuck states:

- `pay_order=PROCESSING` after timeout.
- `pay_order=CLOSING` without close confirmation.
- `refund_order=PROCESSING` without final result.
- `outbox_event=FAILED` or stuck `SENDING`.
- channel callback received but local processing failed.
- success after close.
- refund before local success.

Task behavior:

- Use exponential backoff.
- Use task idempotency key.
- Record each attempt.
- Stop at max retry and move to `MANUAL_REVIEW`.

### 13.2 Reconciliation

Reconciliation is the last line of defense.

Daily flow:

1. Download channel payment/refund bills.
2. Normalize channel records.
3. Match against local `pay_order`, `refund_order`, and `settlement_detail`.
4. Classify differences:
   - channel success, local processing.
   - local success, channel missing.
   - amount mismatch.
   - duplicated local event.
   - refund success but no local refund order.
5. Auto-repair safe differences through state-machine transitions and ledger compensation.
6. Send unsafe differences to manual review.

## 14. Observability And Audit

### 14.1 OpenTelemetry

Use automatic instrumentation for:

- HTTP/gRPC.
- MySQL.
- Redis.
- Kafka/MQ.

Use business spans for:

- payment create.
- channel request.
- callback receive and verify.
- idempotency check.
- state transition.
- outbox write and relay send.
- active query.
- refund create and finalization.
- reconciliation repair.

Span/log attributes:

- `trace_id`
- `span_id`
- `pay_order_no`
- `refund_order_no`
- `business_order_no`
- `merchant_id`
- `channel`
- `channel_order_no`
- `event_id`
- `idempotency_key`
- `state_from`
- `state_to`
- `error_code`

### 14.2 Metrics

Required metrics:

- payment success rate by channel.
- refund success rate by channel.
- p95/p99 latency by API and channel.
- callback delay.
- active query count.
- stuck `PROCESSING` orders.
- outbox pending and failed count.
- reconciliation difference count.
- manual review backlog.

### 14.3 Audit-Grade Tracing

Normal tracing can be sampled and short-lived. Payment audit tracing cannot depend only on APM traces.

Create append-only `audit_event` records for:

- payment creation.
- channel request and response.
- callback receive and signature verification.
- idempotency hit/miss.
- state transition before/after.
- refund amount freeze/unfreeze.
- ledger entry creation.
- outbox event creation and send result.
- compensation execution.
- reconciliation repair.
- manual operation.

Audit event requirements:

- No sampling for key business events.
- Append-only.
- Sensitive fields masked or encrypted.
- Payload hash instead of raw sensitive payload where possible.
- Optional hash chain/signature for tamper evidence.
- Long retention in audit store, data lake, WORM storage, or compliance archive.

## 15. Failure Drills

### 15.1 DB Commit Succeeds, MQ Send Fails

Use Outbox Pattern. Business state and outbox event commit together. Relay retries MQ send until success. Consumers handle duplicates with `event_id` and state-machine idempotency.

### 15.2 Refund Order Insert Fails

If local transaction fails, rollback and do not call the channel. Upstream retries with the same `refund_request_no`. If a legacy system already called the channel before local insert, use `external_call_record`, channel request id, active query, reconciliation, and manual repair to rebuild missing local state.

### 15.3 Channel Callback Never Arrives

Do not wait forever for callback. Scheduled tasks actively query channel state. Payment can timeout-close after validity window. Refund should move from `PROCESSING` to `UNKNOWN` or `MANUAL_REVIEW`, then be repaired by query or reconciliation.

### 15.4 Callback, Query, And Reconciliation Race

All final state transitions must use conditional updates. Only the first successful transition may create downstream ledger or outbox side effects. Later duplicate paths become idempotent no-ops.

## 16. Security And Compliance

- Verify channel callbacks with signature, timestamp, nonce, and replay checks.
- Store channel secrets in secret manager, not code or config tables in plaintext.
- Encrypt sensitive request/response fields where required.
- Mask PII, card data, and account data in logs.
- Separate operator permissions for manual refund, reconciliation repair, and ledger adjustment.
- All manual operations must create audit events.
- Use least privilege database accounts by service.

## 17. API Sketch

### Create Payment

```http
POST /payments
Idempotency-Key: <business-pay-request-no>
```

Request:

```json
{
  "businessOrderNo": "BIZ001",
  "merchantId": "M001",
  "amount": 10000,
  "currency": "CNY",
  "channel": "ALIPAY",
  "expireAt": "2026-05-04T12:30:00+08:00"
}
```

Response:

```json
{
  "payOrderNo": "PAY001",
  "status": "PROCESSING",
  "channelPayPayload": {}
}
```

### Create Refund

```http
POST /refunds
Idempotency-Key: <refund-request-no>
```

Request:

```json
{
  "payOrderNo": "PAY001",
  "refundRequestNo": "RQ001",
  "amount": 3000,
  "reason": "USER_REQUEST"
}
```

Response:

```json
{
  "refundOrderNo": "RF001",
  "status": "INIT"
}
```

## 18. Key Invariants

- One business order may have many payment attempts, but only one final successful payment can trigger fulfillment.
- Channel-confirmed payment success must never be overwritten by close intent.
- Refund success must never be discarded because local payment success was delayed.
- `refunded_amount` means committed refund success, not processing refund.
- Over-refund is prevented by DB amount constraints and refund idempotency, not by Redis locks.
- Ledger is append-only; corrections use reverse entries.
- Split records are order-rule facts; settlement records are account-money facts.
- Every local state change that needs downstream notification writes an outbox event in the same DB transaction.
- MQ consumers are idempotent because duplicate delivery is expected.
- Callback, active query, compensation, and reconciliation must converge through the same state machine.
- Audit events for key financial actions are append-only and not sampled.

## 19. Source Topics Kept, Adapted, Or Excluded

| Source Topic | Decision | Reason |
| --- | --- | --- |
| Payment service boundary design | Kept | Core payment architecture. |
| `business_order` and `pay_order` as `1:N` | Kept | Required for payment retries and channel switching. |
| Out-of-order `SUCCESS` / `CLOSE` / `REFUND` | Kept | Critical for real payment correctness. |
| `split_order` versus `settlement_detail` | Kept | Core split and ledger domain separation. |
| Append-only ledger and double-entry | Kept | Required for audit, rebuild, and compensation. |
| Partial refund and over-refund prevention | Kept | Core refund correctness. |
| Account freeze model | Kept | Correctly separates pending from committed refund facts. |
| Kafka exactly-once | Adapted | Kept only as a caveat; payment correctness still needs outbox and idempotency. |
| Outbox Pattern | Kept | Core reliable event design. |
| MQ duplicate consumption | Kept | Required for downstream idempotency. |
| MySQL RR, row locks, gap locks, idempotent SQL | Adapted | Kept only where it affects financial state updates and constraints. |
| Redis distributed lock pitfalls | Adapted | Kept as a warning not to rely on Redis locks for money constraints. |
| CPU hotspot, lock contention, p99 latency | Adapted | Kept as operational concerns and metrics, not core domain design. |
| Trace propagation, OpenTelemetry, audit tracing | Kept | Required for payment evidence chain and production operations. |
| DB commit success but MQ failure | Kept | Core failure drill solved by outbox. |
| Refund order insert failure | Kept | Core failure drill and call-order rule. |
| Channel callback never arrives | Kept | Core compensation and reconciliation design. |
| Go GMP scheduler | Excluded | Runtime internals; not needed for payment architecture unless implementing a Go runtime deep dive. |
| Go `defer` implementation | Excluded | Language trivia; no direct solution impact. |
| Go escape analysis | Excluded | Performance trivia; not a payment-system design point. |
| Million-connection gateway | Excluded | More relevant to IM/WebSocket gateway; payment APIs are request/response and callback oriented. |
| Heartbeat and backpressure for connections | Excluded | Relevant to long-lived connection gateways, not core payment platform. |
| Connection sharding/session registry | Excluded | Same reason; not a payment-domain concern. |
| Redis Cluster slot migration and gossip | Excluded | Infrastructure operation detail; useful for platform SRE, not payment solution design. |

## 20. Open Clarifications

- Does the platform need wallet/balance accounts, or only third-party channel payment and merchant settlement?
- Is split settlement required in phase 1, or only payment and refund?
- Which channels are required first: WeChat, Alipay, bank card, internal wallet, or PSP aggregator?
- What are the required settlement cycles: real-time, T+1, or merchant-configurable?
- What compliance baseline applies: PCI DSS, local payment license requirements, SOX-style audit, or internal audit only?
- What is the expected peak TPS for payment create, callback, refund, and reconciliation repair?

