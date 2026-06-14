package domain

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	idDateLayout       = "20060102"
	defaultDataVersion = 1
	defaultSystemVer   = 1
	defaultRoomCode    = 0
	defaultDBShard     = 0
	defaultTableShard  = 0
	defaultEnvCode     = 1
	defaultReserved    = 0
	defaultBlockSize   = 100
	maxSequenceValue   = 99999999
)

var (
	defaultIDGenerator = NewBusinessIDGenerator(BusinessIDGeneratorConfig{
		DataVersion:   defaultDataVersion,
		SystemVersion: defaultSystemVer,
		RoomCode:      defaultRoomCode,
		DBShard:       defaultDBShard,
		TableShard:    defaultTableShard,
		EnvCode:       defaultEnvCode,
		Reserved:      defaultReserved,
		BlockSize:     defaultBlockSize,
		SequenceStore: NewMemorySequenceStore(),
	})
	defaultSystemCodeByPrefix = map[string]int{
		"AUD":  900,
		"BIZ":  100,
		"CHP":  300,
		"CHR":  301,
		"EVT":  700,
		"PAY":  200,
		"RF":   201,
		"SET":  500,
		"SPL":  400,
		"TASK": 800,
	}
	defaultBusinessCodeByPrefix = map[string]int{
		"AUD":  0,
		"BIZ":  1,
		"CHP":  1,
		"CHR":  2,
		"EVT":  1,
		"PAY":  1,
		"RF":   2,
		"SET":  1,
		"SPL":  1,
		"TASK": 1,
	}
)

type BusinessIDGeneratorConfig struct {
	DataVersion   int
	SystemVersion int
	RoomCode      int
	DBShard       int
	TableShard    int
	EnvCode       int
	Reserved      int
	BlockSize     int64
	SequenceStore SequenceStore
}

type IDSegments struct {
	SystemCode   int
	BusinessCode int
	DBShard      int
	TableShard   int
}

type BusinessIDGenerator struct {
	mu            sync.Mutex
	dataVersion   int
	systemVersion int
	roomCode      int
	dbShard       int
	tableShard    int
	envCode       int
	reserved      int
	blockSize     int64
	store         SequenceStore
	segments      map[string]sequenceWindow
	now           func() time.Time
}

type sequenceWindow struct {
	next int64
	max  int64
}

type SequenceStore interface {
	Reserve(key string, step int64) (start int64, end int64, err error)
}

type MemorySequenceStore struct {
	mu        sync.Mutex
	sequences map[string]int64
}

func NewMemorySequenceStore() *MemorySequenceStore {
	return &MemorySequenceStore{sequences: map[string]int64{}}
}

func (s *MemorySequenceStore) Reserve(key string, step int64) (int64, int64, error) {
	if step <= 0 {
		return 0, 0, NewError("INVALID_SEQUENCE_STEP", "sequence step must be positive")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	current := s.sequences[key]
	start := current
	end := current + step - 1
	if end > maxSequenceValue {
		start = 0
		end = step - 1
	}
	s.sequences[key] = end + 1
	if s.sequences[key] > maxSequenceValue {
		s.sequences[key] = 0
	}
	return start, end, nil
}

func NewBusinessIDGenerator(cfg BusinessIDGeneratorConfig) *BusinessIDGenerator {
	if cfg.SequenceStore == nil {
		cfg.SequenceStore = NewMemorySequenceStore()
	}
	if cfg.BlockSize <= 0 {
		cfg.BlockSize = defaultBlockSize
	}
	validateRange("data version", cfg.DataVersion, 0, 9)
	validateRange("system version", cfg.SystemVersion, 0, 9)
	validateRange("room code", cfg.RoomCode, 0, 99)
	validateRange("db shard", cfg.DBShard, 0, 99)
	validateRange("table shard", cfg.TableShard, 0, 99)
	validateRange("env code", cfg.EnvCode, 0, 9)
	validateRange("reserved", cfg.Reserved, 0, 99)

	return &BusinessIDGenerator{
		dataVersion:   cfg.DataVersion,
		systemVersion: cfg.SystemVersion,
		roomCode:      cfg.RoomCode,
		dbShard:       cfg.DBShard,
		tableShard:    cfg.TableShard,
		envCode:       cfg.EnvCode,
		reserved:      cfg.Reserved,
		blockSize:     cfg.BlockSize,
		store:         cfg.SequenceStore,
		segments:      map[string]sequenceWindow{},
		now: func() time.Time {
			return time.Now().UTC()
		},
	}
}

func NewID(prefix string) string {
	id, err := defaultIDGenerator.Next(prefix, IDSegments{
		SystemCode:   systemCodeForPrefix(prefix),
		BusinessCode: businessCodeForPrefix(prefix),
	})
	if err != nil {
		panic(err)
	}
	return id
}

func (g *BusinessIDGenerator) Next(sequenceKey string, segments IDSegments) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	validateRange("system code", segments.SystemCode, 0, 999)
	validateRange("business code", segments.BusinessCode, 0, 99)

	dbShard := g.dbShard
	if segments.DBShard != 0 {
		dbShard = segments.DBShard
	}
	tableShard := g.tableShard
	if segments.TableShard != 0 {
		tableShard = segments.TableShard
	}
	validateRange("db shard", dbShard, 0, 99)
	validateRange("table shard", tableShard, 0, 99)

	seq, err := g.nextSequence(sequenceKey)
	if err != nil {
		return "", err
	}

	datePart := g.now().UTC().Format(idDateLayout)
	return fmt.Sprintf(
		"%s%d%d%03d%02d%02d%02d%02d%d%02d%08d",
		datePart,
		g.dataVersion,
		g.systemVersion,
		segments.SystemCode,
		segments.BusinessCode,
		g.roomCode,
		dbShard,
		tableShard,
		g.envCode,
		g.reserved,
		seq,
	), nil
}

func (g *BusinessIDGenerator) nextSequence(key string) (int64, error) {
	window, ok := g.segments[key]
	if !ok || window.next > window.max {
		start, end, err := g.store.Reserve(key, g.blockSize)
		if err != nil {
			return 0, err
		}
		window = sequenceWindow{next: start, max: end}
	}
	seq := window.next
	window.next++
	g.segments[key] = window
	return seq, nil
}

func systemCodeForPrefix(prefix string) int {
	normalized := normalizeKey(prefix)
	if code, ok := defaultSystemCodeByPrefix[normalized]; ok {
		return code
	}
	return foldToRange(normalized, 1000)
}

func businessCodeForPrefix(prefix string) int {
	normalized := normalizeKey(prefix)
	if code, ok := defaultBusinessCodeByPrefix[normalized]; ok {
		return code
	}
	return foldToRange(normalized, 100)
}

func normalizeKey(key string) string {
	return strings.ToUpper(strings.TrimSpace(key))
}

func foldToRange(s string, mod int) int {
	sum := 0
	for _, r := range s {
		sum += int(r)
	}
	return sum % mod
}

func validateRange(name string, value, min, max int) {
	if value < min || value > max {
		panic(fmt.Sprintf("%s out of range: %d", name, value))
	}
}
