package service

import (
	"time"

	"payment-system/internal/domain"
	"payment-system/internal/repository"
)

type LedgerEntry struct {
	AccountNo string
	Direction string
	Amount    int64
}

type LedgerService struct {
	Outbox OutboxService
	Audit  AuditService
}

func (s LedgerService) PostDoubleEntry(tx *repository.Tx, sourceType, sourceID string, entries []LedgerEntry) (string, error) {
	var debit, credit int64
	for _, entry := range entries {
		switch entry.Direction {
		case "DEBIT":
			debit += entry.Amount
		case "CREDIT":
			credit += entry.Amount
		default:
			return "", domain.NewError("INVALID_LEDGER_DIRECTION", "ledger direction must be DEBIT or CREDIT")
		}
	}
	if debit != credit {
		return "", domain.NewError("LEDGER_UNBALANCED", "double-entry ledger entries must balance")
	}

	settlementNo := domain.NewID("SET")
	now := time.Now().UTC()
	for _, entry := range entries {
		signed := entry.Amount
		if entry.Direction == "DEBIT" {
			signed = -entry.Amount
		}
		tx.State.SettlementDetails = append(tx.State.SettlementDetails, domain.SettlementDetail{
			SettlementNo: settlementNo,
			SourceType:   sourceType,
			SourceID:     sourceID,
			AccountNo:    entry.AccountNo,
			Direction:    entry.Direction,
			Amount:       entry.Amount,
			SignedAmount: signed,
			CreatedAt:    now,
		})
		tx.State.AccountBalances[entry.AccountNo] += signed
	}
	s.Outbox.Add(tx, "SETTLEMENT", settlementNo, "LEDGER_POSTED", "ledger-events", settlementNo, map[string]any{
		"source_type": sourceType,
		"source_id": sourceID,
		"settlement_no": settlementNo,
	})
	s.Audit.Record(tx, "LEDGER_POSTED", map[string]any{
		"source_type": sourceType,
		"source_id": sourceID,
		"settlement_no": settlementNo,
	})
	return settlementNo, nil
}
