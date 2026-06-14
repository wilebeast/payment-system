package domain

import (
	"sync"
	"testing"
	"time"
)

func TestBusinessIDGeneratorNextMatchesDocumentLayout(t *testing.T) {
	gen := NewBusinessIDGenerator(BusinessIDGeneratorConfig{
		DataVersion:   2,
		SystemVersion: 3,
		RoomCode:      4,
		DBShard:       5,
		TableShard:    6,
		EnvCode:       1,
		Reserved:      7,
		BlockSize:     100,
		SequenceStore: NewMemorySequenceStore(),
	})
	gen.now = func() time.Time {
		return time.Date(2026, 6, 14, 9, 30, 45, 0, time.UTC)
	}

	id, err := gen.Next("PAY", IDSegments{
		SystemCode:   12,
		BusinessCode: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(id) != 32 {
		t.Fatalf("unexpected id length: %d, value=%s", len(id), id)
	}
	if id != "20260614230120104050610700000000" {
		t.Fatalf("unexpected id layout: %s", id)
	}
}

func TestBusinessIDGeneratorUsesCachedSequenceBlock(t *testing.T) {
	store := NewMemorySequenceStore()
	gen := NewBusinessIDGenerator(BusinessIDGeneratorConfig{
		DataVersion:   1,
		SystemVersion: 1,
		BlockSize:     2,
		SequenceStore: store,
	})
	gen.now = func() time.Time {
		return time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC)
	}

	first, err := gen.Next("PAY", IDSegments{SystemCode: 200, BusinessCode: 1})
	if err != nil {
		t.Fatal(err)
	}
	second, err := gen.Next("PAY", IDSegments{SystemCode: 200, BusinessCode: 1})
	if err != nil {
		t.Fatal(err)
	}
	third, err := gen.Next("PAY", IDSegments{SystemCode: 200, BusinessCode: 1})
	if err != nil {
		t.Fatal(err)
	}

	if first[24:] != "00000000" {
		t.Fatalf("unexpected first sequence: %s", first)
	}
	if second[24:] != "00000001" {
		t.Fatalf("unexpected second sequence: %s", second)
	}
	if third[24:] != "00000002" {
		t.Fatalf("unexpected third sequence: %s", third)
	}
}

func TestBusinessIDGeneratorUniqueUnderConcurrency(t *testing.T) {
	gen := NewBusinessIDGenerator(BusinessIDGeneratorConfig{
		DataVersion:   1,
		SystemVersion: 1,
		BlockSize:     100,
		SequenceStore: NewMemorySequenceStore(),
	})
	const n = 2000

	ids := make(chan string, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := gen.Next("RF", IDSegments{SystemCode: 201, BusinessCode: 2})
			if err != nil {
				t.Error(err)
				return
			}
			ids <- id
		}()
	}
	wg.Wait()
	close(ids)

	seen := make(map[string]struct{}, n)
	for id := range ids {
		if _, ok := seen[id]; ok {
			t.Fatalf("duplicate id generated: %s", id)
		}
		seen[id] = struct{}{}
	}
}
