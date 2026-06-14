package domain

import "testing"

func TestNewMoneyFromDecimal(t *testing.T) {
	m, err := NewMoneyFromDecimal("12.34", "cny")
	if err != nil {
		t.Fatal(err)
	}
	if m.Currency() != "CNY" {
		t.Fatalf("unexpected currency: %s", m.Currency())
	}
	if m.MinorUnits() != 1234 {
		t.Fatalf("unexpected minor units: %d", m.MinorUnits())
	}
	if got := m.String(); got != "12.34" {
		t.Fatalf("unexpected string value: %s", got)
	}
}

func TestNewMoneyFromDecimalRejectsUnsupportedScale(t *testing.T) {
	if _, err := NewMoneyFromDecimal("1.001", "CNY"); err == nil {
		t.Fatal("expected decimal scale validation error")
	}
}

func TestMoneyAddSubAndCmp(t *testing.T) {
	left := MustMoneyFromMinorUnits(1500, "CNY")
	right := MustMoneyFromMinorUnits(200, "CNY")

	sum, err := left.Add(right)
	if err != nil {
		t.Fatal(err)
	}
	if sum.MinorUnits() != 1700 {
		t.Fatalf("unexpected sum: %d", sum.MinorUnits())
	}

	diff, err := left.Sub(right)
	if err != nil {
		t.Fatal(err)
	}
	if diff.MinorUnits() != 1300 {
		t.Fatalf("unexpected diff: %d", diff.MinorUnits())
	}

	cmp, err := left.Cmp(right)
	if err != nil {
		t.Fatal(err)
	}
	if cmp != 1 {
		t.Fatalf("unexpected cmp result: %d", cmp)
	}
}

func TestMoneyRejectsCurrencyMismatch(t *testing.T) {
	cny := MustMoneyFromMinorUnits(100, "CNY")
	usd := MustMoneyFromMinorUnits(100, "USD")

	if _, err := cny.Add(usd); err == nil {
		t.Fatal("expected currency mismatch error")
	}
}

func TestMoneySupportsZeroScaleCurrency(t *testing.T) {
	m, err := NewMoneyFromDecimal("100", "JPY")
	if err != nil {
		t.Fatal(err)
	}
	if m.MinorUnits() != 100 {
		t.Fatalf("unexpected minor units: %d", m.MinorUnits())
	}
	if got := m.String(); got != "100" {
		t.Fatalf("unexpected string value: %s", got)
	}
}
