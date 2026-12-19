package main

import (
	"context"
	"path/filepath"
	"slices"
	"sort"

	"candle/market"
	"candle/pine"
)

const maxPineHistoryPages = 20

func (c *cell) resetPineHistory() {
	c.pineHistoryFrom, c.pineHistoryPages, c.pineHistoryStopped = 0, 0, false
}

func (a *application) pineHistoryError() bool {
	bars, _ := a.displayBars()
	for _, ind := range a.indicators {
		k, ok := kindOf(ind.Kind)
		s := a.series[ind.ID]
		if !ok || k.script == nil || k.script.IsStrategy || s == nil || s.vm == nil {
			continue
		}
		if err, ok := s.vm.Err.(*pine.RunError); ok && err.ArrayIndexOutOfBounds && err.Bar == len(bars)-1 {
			return true
		}
	}
	return false
}

func (f *cachedBarFeed) CachedHistoryBefore(ctx context.Context, symbol, interval string, before int64) []market.Bar {
	if f.root == "" || before <= 0 || ctx.Err() != nil {
		return nil
	}
	key := f.identity
	key.Symbol, key.Interval = symbol, interval
	file := key.path(f.root)
	lock := f.cache.lock(file)
	lock.Lock()
	defer lock.Unlock()
	c := f.cache
	c.disk.Lock()
	defer c.disk.Unlock()
	id := key.group()
	deadline := c.policy.entries[id].Deadline
	if deadline.IsZero() {
		deadline = c.policy.removed[symbol]
	}
	if !c.ticketValidLocked(id, f.ticket) || c.policy.err != nil || !c.policy.members[symbol] && !deadline.IsZero() && !c.nowLocked().Before(deadline) {
		return nil
	}
	if safeKlinePath(f.root, file) != nil || ctx.Err() != nil {
		return nil
	}
	// History recovery must not trim or write the cache while reading it.
	snapshot, ok := c.readLocked(file, key, false)
	if !ok || len(snapshot.Coverage) == 0 || ctx.Err() != nil {
		return nil
	}
	coverage := slices.Clone(snapshot.Coverage)
	coverage = mergeKlineCoverage(coverage[:len(coverage)-1], coverage[len(coverage)-1])
	for _, span := range coverage {
		if span.From > before || span.To < before {
			continue
		}
		start := sort.Search(len(snapshot.Bars), func(i int) bool { return snapshot.Bars[i].T >= span.From })
		stop := sort.Search(len(snapshot.Bars), func(i int) bool { return snapshot.Bars[i].T >= before })
		return slices.Clone(snapshot.Bars[start:stop])
	}
	return nil
}

func (a *application) recoverPineHistory() {
	if a.replay.active || a.set.Chart.Type == "renko" || a.loading || a.older || len(a.bars) == 0 || a.ctx.Err() != nil || a.pineHistoryStopped || !a.pineHistoryError() {
		return
	}
	before := a.bars[0].T
	if a.pineHistoryFrom == before {
		return
	}
	a.pineHistoryFrom, a.older = before, true
	c, ctx, gen, sym, iv := a.cell, a.ctx, a.gen, a.symbol, intradayOf(a.interval)
	allowNetwork := a.pineHistoryPages < maxPineHistoryPages
	networkFeed := a.barFeed(sym)
	source, kind, profile := a.klineProfile(sym)
	key := klineCacheKey{Source: source, Market: kind, Symbol: sym, Interval: iv, Profile: profile}
	root := ""
	if a.icons.dir != "" {
		root = filepath.Join(a.icons.dir, "klines")
	}
	feed := &cachedBarFeed{cache: &a.klines, root: root, identity: key, ticket: a.klines.ticket(key.group())}
	a.spawn(func() {
		got := feed.CachedHistoryBefore(ctx, sym, iv, before)
		network := len(got) == 0 && allowNetwork && ctx.Err() == nil
		var err error
		if network {
			got, err = networkFeed.Klines(ctx, sym, iv, before-1, fullPageBars)
		}
		a.postStream(sym, c, func() {
			if gen != c.gen {
				return
			}
			a.on(c, func() {
				a.older = false
				if network {
					a.pineHistoryPages++
				}
				if ctx.Err() != nil || a.replay.active || a.set.Chart.Type == "renko" || len(a.bars) == 0 || a.bars[0].T != before {
					return
				}
				if network && (err != nil || len(got) < fullPageBars) {
					a.pineHistoryStopped = true
				}
				if err != nil {
					return
				}
				got = got[:sort.Search(len(got), func(i int) bool { return got[i].T >= before })]
				if len(got) == 0 {
					a.pineHistoryStopped = true
					return
				}
				a.bars = append(got, a.bars...)
				if a.feedPage != nil {
					a.feedPage = &feedPage{bars: a.bars}
				}
				a.historyChanged()
				a.refreshIndicator()
			})
		})
	})
}
