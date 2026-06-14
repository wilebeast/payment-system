package domain

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

var currencyScale = map[string]uint8{
	"BHD": 3,
	"CNY": 2,
	"EUR": 2,
	"GBP": 2,
	"HKD": 2,
	"JPY": 0,
	"KRW": 0,
	"KWD": 3,
	"OMR": 3,
	"USD": 2,
}

type Money struct {
	amount   int64
	currency string
}

type moneyJSON struct {
	MinorUnits int64  `json:"minor_units"`
	Currency   string `json:"currency"`
	Decimal    string `json:"decimal"`
}

func NewMoneyFromMinorUnits(amount int64, currency string) (Money, error) {
	normalized, scale, err := normalizeCurrency(currency)
	if err != nil {
		return Money{}, err
	}
	_ = scale
	return Money{
		amount:   amount,
		currency: normalized,
	}, nil
}

func MustMoneyFromMinorUnits(amount int64, currency string) Money {
	m, err := NewMoneyFromMinorUnits(amount, currency)
	if err != nil {
		panic(err)
	}
	return m
}

func ZeroMoney(currency string) (Money, error) {
	return NewMoneyFromMinorUnits(0, currency)
}

func MustZeroMoney(currency string) Money {
	return MustMoneyFromMinorUnits(0, currency)
}

func NewMoneyFromDecimal(amount, currency string) (Money, error) {
	normalized, scale, err := normalizeCurrency(currency)
	if err != nil {
		return Money{}, err
	}

	negative := false
	raw := strings.TrimSpace(amount)
	if raw == "" {
		return Money{}, NewError("INVALID_AMOUNT", "amount is required")
	}
	if raw[0] == '+' {
		raw = raw[1:]
	} else if raw[0] == '-' {
		negative = true
		raw = raw[1:]
	}
	if raw == "" {
		return Money{}, NewError("INVALID_AMOUNT", "amount is required")
	}

	parts := strings.Split(raw, ".")
	if len(parts) > 2 {
		return Money{}, NewError("INVALID_AMOUNT", "amount format is invalid")
	}

	integerPart := parts[0]
	if integerPart == "" {
		integerPart = "0"
	}
	if !digitsOnly(integerPart) {
		return Money{}, NewError("INVALID_AMOUNT", "amount format is invalid")
	}

	fractionPart := ""
	if len(parts) == 2 {
		fractionPart = parts[1]
		if !digitsOnly(fractionPart) {
			return Money{}, NewError("INVALID_AMOUNT", "amount format is invalid")
		}
	}
	if len(fractionPart) > int(scale) {
		return Money{}, NewError("INVALID_AMOUNT", fmt.Sprintf("currency %s supports up to %d decimal places", normalized, scale))
	}

	minor, err := strconv.ParseInt(integerPart+fractionPart+strings.Repeat("0", int(scale)-len(fractionPart)), 10, 64)
	if err != nil {
		return Money{}, NewError("INVALID_AMOUNT", "amount is out of range")
	}
	if negative {
		minor = -minor
	}

	return Money{
		amount:   minor,
		currency: normalized,
	}, nil
}

func (m Money) Currency() string {
	return m.currency
}

func (m Money) MinorUnits() int64 {
	return m.amount
}

func (m Money) Scale() uint8 {
	scale, ok := currencyScale[m.currency]
	if !ok {
		return 0
	}
	return scale
}

func (m Money) IsZero() bool {
	return m.amount == 0
}

func (m Money) MarshalJSON() ([]byte, error) {
	return json.Marshal(moneyJSON{
		MinorUnits: m.amount,
		Currency:   m.currency,
		Decimal:    m.String(),
	})
}

func (m *Money) UnmarshalJSON(data []byte) error {
	var raw moneyJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	value, err := NewMoneyFromMinorUnits(raw.MinorUnits, raw.Currency)
	if err != nil {
		return err
	}
	*m = value
	return nil
}

func (m Money) Add(other Money) (Money, error) {
	if err := ensureSameCurrency(m, other); err != nil {
		return Money{}, err
	}
	return Money{
		amount:   m.amount + other.amount,
		currency: m.currency,
	}, nil
}

func (m Money) Sub(other Money) (Money, error) {
	if err := ensureSameCurrency(m, other); err != nil {
		return Money{}, err
	}
	return Money{
		amount:   m.amount - other.amount,
		currency: m.currency,
	}, nil
}

func (m Money) Cmp(other Money) (int, error) {
	if err := ensureSameCurrency(m, other); err != nil {
		return 0, err
	}
	switch {
	case m.amount < other.amount:
		return -1, nil
	case m.amount > other.amount:
		return 1, nil
	default:
		return 0, nil
	}
}

func (m Money) String() string {
	scale := int(m.Scale())
	if scale == 0 {
		return strconv.FormatInt(m.amount, 10)
	}

	sign := ""
	value := m.amount
	if value < 0 {
		sign = "-"
		value = -value
	}

	base := pow10(scale)
	integerPart := value / base
	fractionPart := value % base
	return fmt.Sprintf("%s%d.%0*d", sign, integerPart, scale, fractionPart)
}

func normalizeCurrency(currency string) (string, uint8, error) {
	normalized := strings.ToUpper(strings.TrimSpace(currency))
	scale, ok := currencyScale[normalized]
	if !ok {
		return "", 0, NewError("INVALID_CURRENCY", fmt.Sprintf("currency %q is not supported", currency))
	}
	return normalized, scale, nil
}

func ensureSameCurrency(left, right Money) error {
	if left.currency != right.currency {
		return NewError("CURRENCY_MISMATCH", fmt.Sprintf("currency mismatch: %s vs %s", left.currency, right.currency))
	}
	return nil
}

func digitsOnly(s string) bool {
	if s == "" {
		return true
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func pow10(scale int) int64 {
	result := int64(1)
	for i := 0; i < scale; i++ {
		result *= 10
	}
	return result
}
