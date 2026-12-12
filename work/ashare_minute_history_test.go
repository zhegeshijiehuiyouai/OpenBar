package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"candle/market"
)

func TestAShareMinuteHistoryPassesOldBoundaryAndStaysPortable(t *testing.T) {
	a := testApp()
	a.open("SSE:600795", "1m")
	a.loading = false
	loc, _ := time.LoadLocation("Asia/Shanghai")
	start := time.Date(2026, 7, 21, 9, 30, 0, 0, loc)
	var bars []market.Bar
	for day := start; day.Before(time.Date(2026, 11, 20, 0, 0, 0, 0, loc)); day = day.AddDate(0, 0, 1) {
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
			continue
		}
		for minute := 0; minute < 240; minute++ {
			offset := minute
			if minute >= 120 {
				offset += 90
			}
			bars = append(bars, market.Bar{T: day.Add(time.Duration(offset) * time.Minute).UnixMilli(), O: 5, H: 5.1, L: 4.9, C: 5, V: 100})
		}
	}
	a.bars, a.atStart = bars[len(bars)-1000:], false
	a.icons.dir = t.TempDir()
	a.set.Watch = append(a.set.Watch, a.symbol)
	a.syncKlinePolicy()
	key := klineCacheKey{Source: "Eastmoney", Market: "sse", Symbol: a.symbol, Interval: "1m", Profile: "adjusted"}
	snapshot := klineSnapshot{Version: klineCacheVersion, Key: key, Bars: bars, Coverage: []klineCoverage{{From: bars[0].T, To: bars[len(bars)-1].T}}}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	file := key.path(filepath.Join(a.icons.dir, "klines"))
	if err := atomicKlineWrite(file, data); err != nil {
		t.Fatal(err)
	}
	var pending []func()
	a.spawn = func(fn func()) {
		if a.older {
			pending = append(pending, fn)
		}
	}
	tt := newTester(a, true)
	defer tt.Close()
	for pages := 0; pages < 40 && len(a.bars) < len(bars)-1000; pages++ {
		if len(pending) == 0 {
			a.view.offset = -float32(len(a.bars) - 1)
			a.loadOlder()
		}
		if len(pending) == 0 {
			t.Fatalf("history stopped before July: bars=%d atStart=%v", len(a.bars), a.atStart)
		}
		fn := pending[0]
		pending = pending[1:]
		fn()
		tt.Frame()
	}
	if a.bars[0].T >= time.Date(2026, 7, 28, 0, 0, 0, 0, loc).UnixMilli() || !a.olderFailed.IsZero() {
		t.Fatalf("old boundary was retained: %v, failure=%v", time.UnixMilli(a.bars[0].T).In(loc), a.olderFailed)
	}
	shot(t, tt, "ashare-minute-history")
	restarted := testApp()
	restarted.open("SSE:600795", "1m")
	restarted.icons.dir = a.icons.dir
	restarted.set.Watch = append(restarted.set.Watch, restarted.symbol)
	restarted.syncKlinePolicy()
	feed := restarted.barFeed(restarted.symbol)
	page, err := feed.Klines(restarted.ctx, restarted.symbol, "1m", bars[1000].T-1, 1000)
	if err != nil || len(page) != 1000 || page[0].T != bars[0].T {
		t.Fatalf("portable cached minute history: %d, %v", len(page), err)
	}
}
