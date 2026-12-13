package ledger

import (
	"context"
	"strconv"
	"sync"
	"time"
)

const maxCachedLedgerEntries = 64

type cachedStockBase struct {
	state            stockState
	syncCheckedAt    string
	syncMessage      string
	positions        map[string]*stockPosition
	closed           []ClosedItem
	dividendChannels map[string][]cashPart
	ids              []string
	instruments      []Instrument
	held             []Instrument
}

type cachedPortfolioSnapshot struct {
	portfolio Portfolio
	members   []portfolioMember
	latest    string
}

type readFlight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	val     any
	err     error
}

// ledgerReadCache holds immutable, integrity-verified read projections keyed
// by SQLite's monotonic ChangeVersion. Any committed write or out-of-band SQL
// edit advances ChangeVersion and discards all cached entries immediately.
type ledgerReadCache struct {
	mu        sync.Mutex
	valid     bool
	version   uint64
	stock     map[string]cachedStockBase
	basis     map[string]AnalysisBasis
	summary   map[string]EffectiveSummary
	portfolio map[string]cachedPortfolioSnapshot
	flights   map[string]*readFlight
}

func newLedgerReadCache() *ledgerReadCache {
	return &ledgerReadCache{
		stock:     make(map[string]cachedStockBase),
		basis:     make(map[string]AnalysisBasis),
		summary:   make(map[string]EffectiveSummary),
		portfolio: make(map[string]cachedPortfolioSnapshot),
		flights:   make(map[string]*readFlight),
	}
}

func (c *ledgerReadCache) syncVersionLocked(ver uint64) {
	if c.valid && c.version == ver {
		return
	}
	c.valid = true
	c.version = ver
	clear(c.stock)
	clear(c.basis)
	clear(c.summary)
	clear(c.portfolio)
}

func (c *ledgerReadCache) do(
	ctx context.Context,
	ver uint64,
	kind, key string,
	lookup func() (any, bool),
	store func(any),
	compute func(context.Context) (any, error),
	confirmVersion func(context.Context) (uint64, error),
) (any, error) {
	flightKey := strconv.FormatUint(ver, 10) + "|" + kind + "|" + key

	c.mu.Lock()
	c.syncVersionLocked(ver)
	if v, ok := lookup(); ok {
		c.mu.Unlock()
		return v, nil
	}
	f, running := c.flights[flightKey]
	if !running {
		fctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		f = &readFlight{done: make(chan struct{}), cancel: cancel, waiters: 1}
		c.flights[flightKey] = f
		go func(flight *readFlight) {
			defer flight.cancel()
			val, err := compute(fctx)
			var verAfter uint64
			var verErr error
			if err == nil {
				verAfter, verErr = confirmVersion(fctx)
			}
			c.mu.Lock()
			if err == nil && verErr == nil && verAfter == ver {
				c.syncVersionLocked(ver)
				store(val)
			}
			flight.val, flight.err = val, err
			if c.flights[flightKey] == flight {
				delete(c.flights, flightKey)
			}
			close(flight.done)
			c.mu.Unlock()
		}(f)
	} else {
		f.waiters++
	}
	c.mu.Unlock()

	select {
	case <-f.done:
		return f.val, f.err
	case <-ctx.Done():
		c.mu.Lock()
		f.waiters--
		if f.waiters == 0 {
			f.cancel()
		}
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (s *Store) cachedAnalysisBasis(
	ctx context.Context,
	id, from, to string,
	since int64,
	compute func(context.Context) (AnalysisBasis, error),
) (AnalysisBasis, error) {
	if s.cache == nil || s.db == nil {
		return compute(ctx)
	}
	ver, err := s.db.ChangeVersion(ctx)
	if err != nil {
		return compute(ctx)
	}
	key := id + "|" + from + "|" + to + "|" + strconv.FormatInt(since, 10)
	v, err := s.cache.do(
		ctx,
		ver,
		"basis",
		key,
		func() (any, bool) {
			b, ok := s.cache.basis[key]
			return b, ok
		},
		func(val any) {
			if len(s.cache.basis) >= maxCachedLedgerEntries {
				clear(s.cache.basis)
			}
			s.cache.basis[key] = val.(AnalysisBasis)
		},
		func(fctx context.Context) (any, error) {
			return compute(fctx)
		},
		s.db.ChangeVersion,
	)
	if err != nil {
		return AnalysisBasis{}, err
	}
	return v.(AnalysisBasis), nil
}

func (s *Store) cachedEffectiveSummary(
	ctx context.Context,
	id, today string,
	compute func(context.Context) (EffectiveSummary, error),
) (EffectiveSummary, error) {
	if s.cache == nil || s.db == nil {
		return compute(ctx)
	}
	ver, err := s.db.ChangeVersion(ctx)
	if err != nil {
		return compute(ctx)
	}
	key := id + "|" + today
	v, err := s.cache.do(
		ctx,
		ver,
		"summary",
		key,
		func() (any, bool) {
			sum, ok := s.cache.summary[key]
			return sum, ok
		},
		func(val any) {
			if len(s.cache.summary) >= maxCachedLedgerEntries {
				clear(s.cache.summary)
			}
			s.cache.summary[key] = val.(EffectiveSummary)
		},
		func(fctx context.Context) (any, error) {
			return compute(fctx)
		},
		s.db.ChangeVersion,
	)
	if err != nil {
		return EffectiveSummary{}, err
	}
	return v.(EffectiveSummary), nil
}

func (s *Store) cachedStockBookBase(
	ctx context.Context,
	id, today string,
	compute func(context.Context) (cachedStockBase, error),
) (cachedStockBase, error) {
	if s.cache == nil || s.db == nil {
		return compute(ctx)
	}
	ver, err := s.db.ChangeVersion(ctx)
	if err != nil {
		return compute(ctx)
	}
	key := id + "|" + today
	v, err := s.cache.do(
		ctx,
		ver,
		"stock",
		key,
		func() (any, bool) {
			base, ok := s.cache.stock[key]
			return base, ok
		},
		func(val any) {
			if len(s.cache.stock) >= maxCachedLedgerEntries {
				clear(s.cache.stock)
			}
			s.cache.stock[key] = val.(cachedStockBase)
		},
		func(fctx context.Context) (any, error) {
			return compute(fctx)
		},
		s.db.ChangeVersion,
	)
	if err != nil {
		return cachedStockBase{}, err
	}
	return v.(cachedStockBase), nil
}

func (s *Store) cachedPortfolioSnapshot(
	ctx context.Context,
	id, to, today string,
	compute func(context.Context) (cachedPortfolioSnapshot, error),
) (cachedPortfolioSnapshot, error) {
	if s.cache == nil || s.db == nil {
		return compute(ctx)
	}
	ver, err := s.db.ChangeVersion(ctx)
	if err != nil {
		return compute(ctx)
	}
	key := id + "|" + to + "|" + today
	v, err := s.cache.do(
		ctx,
		ver,
		"portfolio",
		key,
		func() (any, bool) {
			snap, ok := s.cache.portfolio[key]
			return snap, ok
		},
		func(val any) {
			if len(s.cache.portfolio) >= maxCachedLedgerEntries {
				clear(s.cache.portfolio)
			}
			s.cache.portfolio[key] = val.(cachedPortfolioSnapshot)
		},
		func(fctx context.Context) (any, error) {
			return compute(fctx)
		},
		s.db.ChangeVersion,
	)
	if err != nil {
		return cachedPortfolioSnapshot{}, err
	}
	return v.(cachedPortfolioSnapshot), nil
}
