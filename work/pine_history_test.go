package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"candle/market"
	"candle/pine"
)

const pineHistoryScript = `//@version=5
indicator("Sample history", overlay=true)
windows = input.int(10, "Windows")
var samples = array.new<float>()
samples.push(volume)
if barstate.islast
    sample = samples.get(windows*150-1)
plot(samples.size())
plot(samples.sum())
`

func pineHistoryBars() []market.Bar {
	bars := make([]market.Bar, 2000)
	for i := range bars {
		price := 100.0
		if i == 1 {
			price = 131
		} else if i == 2 {
			price = 69
		}
		bars[i] = market.Bar{T: 1_700_000_000_000 + int64(i)*14_400_000, O: price, H: price + 2, L: price - 2, C: price, V: 100}
	}
	return bars
}

func pineHistoryApp(t *testing.T, src string) (*application, *indicator) {
	t.Helper()
	a, dir := customApp(t)
	a.icons.dir = t.TempDir()
	a.interval = "4h"
	a.bars, a.atStart = slices.Clone(pineHistoryBars()[1000:]), false
	write(t, filepath.Join(dir, "history.pine"), src)
	files, _ := readScripts(dir, nil)
	a.takeScripts(files, false)
	ind := findInd(a, "pine:history")
	if ind == nil {
		t.Fatal("history script was not added")
	}
	return a, ind
}

func writePineHistoryCache(t *testing.T, a *application, bars []market.Bar, coverage []klineCoverage) string {
	t.Helper()
	source, kind, profile := a.klineProfile(a.symbol)
	key := klineCacheKey{Source: source, Market: kind, Symbol: a.symbol, Interval: a.interval, Profile: profile}
	data, err := json.Marshal(klineSnapshot{Version: klineCacheVersion, Key: key, Bars: bars, Coverage: coverage})
	if err != nil {
		t.Fatal(err)
	}
	file := key.path(filepath.Join(a.icons.dir, "klines"))
	if err := atomicKlineWrite(file, data); err != nil {
		t.Fatal(err)
	}
	return file
}

func requirePineHistoryError(t *testing.T, s *series) {
	t.Helper()
	if s.vm == nil {
		t.Fatal("no Pine machine")
	}
	if e, ok := s.vm.Err.(*pine.RunError); !ok || !e.ArrayIndexOutOfBounds || !strings.Contains(e.Error(), "超出范围") {
		t.Fatalf("want original array error, got %v", s.vm.Err)
	}
}

func pineHistoryTester(a *application) *ui.Tester {
	spawn, older := a.spawn, a.older
	a.spawn, a.older = func(func()) {}, true
	tt := newTester(a, true)
	a.spawn, a.older = spawn, older
	return tt
}

func pineHistoryPaginationBars() []market.Bar {
	bars := append(make([]market.Bar, fullPageBars), pineHistoryBars()...)
	for i := range bars {
		if i < fullPageBars {
			bars[i] = market.Bar{O: 100, H: 101, L: 99, C: 100, V: 100}
		}
		bars[i].T = 1_700_000_000_000 + int64(i)*900_000
	}
	return bars
}

func TestPineHistoryPaginatesAfterCache(t *testing.T) {
	a, ind := pineHistoryApp(t, pineHistoryScript)
	bars := pineHistoryPaginationBars()
	a.interval, a.bars, a.atStart = "15m", slices.Clone(bars[2000:]), true
	ind.Params[0] = 17
	writePineHistoryCache(t, a, bars[1000:], []klineCoverage{{From: bars[1000].T, To: bars[len(bars)-1].T}})
	rt := &klineCacheTransport{bars: bars[:1000]}
	a.bin.HTTP = &http.Client{Transport: rt}
	var jobs, posts []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	a.postModel = func(fn func()) { posts = append(posts, fn) }
	a.view.offset = -20
	a.scale = prices{manual: true, lo: 80, hi: 120}
	view, scale, params := a.view, a.scale, slices.Clone(ind.Params)
	shared := &feedPage{bars: a.bars}
	peer := &cell{symbol: a.symbol, interval: a.interval, bars: shared.bars, feedPage: shared}
	a.feedPage = shared
	a.cells = append(a.cells, peer)
	owner := a.cell
	tt := pineHistoryTester(a)
	defer tt.Close()
	requirePineHistoryError(t, a.seriesFor(ind))
	for page := range 2 {
		if len(jobs) != page+1 {
			t.Fatalf("page %d recovery jobs=%d", page, len(jobs))
		}
		jobs[page]()
		if len(posts) != page+1 || len(owner.bars) != (page+1)*1000 {
			t.Fatalf("background changed chart on page %d", page)
		}
		if len(rt.calls()) != page {
			t.Fatalf("cache-first network calls=%v on page %d", rt.calls(), page)
		}
		if page == 1 {
			owner.bars[len(owner.bars)-1].C = 100.5
			owner.bars[len(owner.bars)-1].V = 555
			a.setActive(1)
		}
		posts[page]()
		a.on(owner, func() {
			tt.Frame()
			if page == 0 {
				requirePineHistoryError(t, a.seriesFor(ind))
			}
		})
	}
	a.on(owner, func() {
		s := a.seriesFor(ind)
		if s.vm.Err != nil || len(a.bars) != 3000 || s.from != 0 || math.IsNaN(s.at(1, len(a.bars)-1)) {
			t.Fatalf("Sample history recovery: bars=%d error=%v from=%d", len(a.bars), s.vm.Err, s.from)
		}
		if a.view != view || a.scale != scale || !slices.Equal(ind.Params, params) || a.bars[2999].C != 100.5 || a.bars[2999].V != 555 {
			t.Fatal("pagination changed viewport, inputs or the live tail")
		}
		if a.feedPage == shared || !slices.Equal(a.feedPage.bars, a.bars) {
			t.Fatal("pagination did not detach the owner's feed page")
		}
	})
	if len(jobs) != 2 || !slices.Equal(rt.calls(), []int{fullPageBars}) || len(peer.bars) != 1000 || peer.feedPage != shared || a.cell != peer {
		t.Fatal("pagination changed the peer or requested unnecessary pages")
	}
	last := owner.bars[len(owner.bars)-1]
	last.C, last.V = 100.75, 777
	next := last
	next.T += 900_000
	a.receiveBars(&sharedFeed{cells: a.cells}, []market.Bar{last, next}, false)
	if len(owner.bars) != 3001 || len(peer.bars) != 1001 || owner.bars[2999] != last || peer.bars[999] != last || owner.bars[3000] != next || peer.bars[1000] != next {
		t.Fatal("detached histories did not follow subsequent live bars")
	}
	if owner.view.offset != view.offset-1 {
		t.Fatal("live append did not preserve the scrolled viewport")
	}
	t.Logf("Sample history cache=1000 network=1000 recovered=3000 live=3001 peer=1001")
}

func TestPineHistoryBudgetStillAllowsCachedRecovery(t *testing.T) {
	a, ind := pineHistoryApp(t, pineHistoryScript)
	bars := pineHistoryPaginationBars()
	a.interval, a.bars, a.atStart = "15m", slices.Clone(bars[2000:]), true
	ind.Params[0] = 17
	a.pineHistoryPages = maxPineHistoryPages
	writePineHistoryCache(t, a, bars, []klineCoverage{{From: bars[0].T, To: bars[len(bars)-1].T}})
	rt := &klineCacheTransport{}
	a.bin.HTTP = &http.Client{Transport: rt}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	tt := pineHistoryTester(a)
	defer tt.Close()
	requirePineHistoryError(t, a.seriesFor(ind))
	if len(jobs) != 1 {
		t.Fatalf("cached recovery jobs=%d", len(jobs))
	}
	jobs[0]()
	tt.Frame()
	if s := a.seriesFor(ind); s.vm.Err != nil || len(a.bars) != len(bars) || len(rt.calls()) != 0 || a.pineHistoryPages != maxPineHistoryPages {
		t.Fatalf("cached recovery with exhausted budget: bars=%d error=%v calls=%v", len(a.bars), s.vm.Err, rt.calls())
	}
}

const pineHistoryInvalidScript = `//@version=5
indicator("Invalid history", overlay=true)
var values = array.new<float>(1)
value = 0.0
if barstate.islast
    value := values.get(1)
plot(value)
`

type pineHistoryTransport struct {
	page  klineCacheTransport
	asks  []int64
	err   error
	noNew bool
}

func (f *pineHistoryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	end, _ := strconv.ParseInt(req.URL.Query().Get("endTime"), 10, 64)
	f.asks = append(f.asks, end)
	if f.err != nil {
		return nil, f.err
	}
	if f.noNew {
		req = req.Clone(req.Context())
		q := req.URL.Query()
		q.Del("endTime")
		req.URL.RawQuery = q.Encode()
	}
	return f.page.RoundTrip(req)
}

func TestPineHistoryStopsNetworkRecovery(t *testing.T) {
	for _, mode := range []string{"failure", "short", "empty", "no new"} {
		t.Run(mode, func(t *testing.T) {
			a, ind := pineHistoryApp(t, pineHistoryInvalidScript)
			a.atStart = true
			bars := pineHistoryBars()
			rt := &pineHistoryTransport{}
			switch mode {
			case "failure":
				rt.err = errors.New("history unavailable")
			case "short":
				rt.page.bars = bars[500:1000]
			case "no new":
				rt.page.bars, rt.noNew = bars[1000:], true
			}
			a.bin.HTTP = &http.Client{Transport: rt}
			var jobs []func()
			a.spawn = func(fn func()) { jobs = append(jobs, fn) }
			tt := pineHistoryTester(a)
			defer tt.Close()
			requirePineHistoryError(t, a.seriesFor(ind))
			original := a.seriesFor(ind).vm.Err
			oldest := a.bars[0].T
			jobs[0]()
			for range 4 {
				tt.Frame()
				requirePineHistoryError(t, a.seriesFor(ind))
			}
			want := 1000
			if mode == "short" {
				want += 500
			}
			if len(a.bars) != want || len(jobs) != 1 || len(rt.asks) != 1 || rt.asks[0] != oldest-1 || a.older || !a.pineHistoryStopped || a.pineHistoryPages != 1 {
				t.Fatalf("%s recovery: bars=%d jobs=%d asks=%v loading=%v stopped=%v pages=%d", mode, len(a.bars), len(jobs), rt.asks, a.older, a.pineHistoryStopped, a.pineHistoryPages)
			}
			if mode != "short" && a.seriesFor(ind).vm.Err != original {
				t.Fatal("unsuccessful recovery replaced the original runtime error")
			}
			a.bars = slices.Clone(bars[900:])
			requirePineHistoryError(t, a.seriesFor(ind))
			if len(jobs) != 1 {
				t.Fatal("new oldest restarted a terminated recovery")
			}
		})
	}
}

func TestPineHistoryNetworkBudgetBelongsToCell(t *testing.T) {
	a, ind := pineHistoryApp(t, pineHistoryInvalidScript)
	bars := make([]market.Bar, 22*fullPageBars)
	for i := range bars {
		bars[i] = market.Bar{T: 1_700_000_000_000 + int64(i)*900_000, O: 100, H: 102, L: 98, C: 100, V: 100}
	}
	a.interval, a.bars, a.atStart = "15m", slices.Clone(bars[21*fullPageBars:]), true
	rt := &pineHistoryTransport{page: klineCacheTransport{bars: bars[:21*fullPageBars]}}
	a.bin.HTTP = &http.Client{Transport: rt}
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	tt := pineHistoryTester(a)
	defer tt.Close()
	peer := *a.cell
	peer.bars, peer.series, peer.indicators = slices.Clone(a.bars), map[int64]*series{}, slices.Clone(a.indicators)
	a.cells = append(a.cells, &peer)
	initialOldest := a.bars[0].T
	requirePineHistoryError(t, a.seriesFor(ind))
	for page := range maxPineHistoryPages {
		if len(jobs) != page+1 {
			t.Fatalf("page %d jobs=%d", page, len(jobs))
		}
		jobs[page]()
		tt.Frame()
		requirePineHistoryError(t, a.seriesFor(ind))
		if len(rt.asks) != page+1 || rt.asks[page] != initialOldest-int64(page*fullPageBars)*900_000-1 {
			t.Fatalf("page %d asks=%v", page, rt.asks)
		}
	}
	if len(jobs) != maxPineHistoryPages+1 || a.pineHistoryPages != maxPineHistoryPages || len(a.bars) != 21*fullPageBars {
		t.Fatalf("network budget: jobs=%d pages=%d bars=%d loading=%v", len(jobs), a.pineHistoryPages, len(a.bars), a.older)
	}
	jobs[maxPineHistoryPages]()
	for range 3 {
		tt.Frame()
		requirePineHistoryError(t, a.seriesFor(ind))
	}
	if len(rt.asks) != maxPineHistoryPages || len(jobs) != maxPineHistoryPages+1 || a.older || !a.pineHistoryStopped {
		t.Fatal("exhausted budget requested another network page")
	}
	a.on(&peer, func() { requirePineHistoryError(t, a.seriesFor(&peer.indicators[0])) })
	if len(jobs) != maxPineHistoryPages+2 {
		t.Fatal("one cell's exhausted budget blocked the peer")
	}
	jobs[maxPineHistoryPages+1]()
	if peer.pineHistoryPages != 1 || len(peer.bars) != 2*fullPageBars || a.pineHistoryPages != maxPineHistoryPages {
		t.Fatal("peer pagination changed the owner's budget or history")
	}
	a.cell.resetPineHistory()
	if a.pineHistoryPages != 0 || a.pineHistoryFrom != 0 || a.pineHistoryStopped {
		t.Fatal("reset retained the previous history request state")
	}
	requirePineHistoryError(t, a.seriesFor(ind))
	if len(jobs) != maxPineHistoryPages+3 {
		t.Fatal("reset did not permit a new recovery")
	}
	jobs[maxPineHistoryPages+2]()
	if a.pineHistoryPages != 1 || len(a.bars) != len(bars) {
		t.Fatal("new recovery did not load the next history page")
	}
}

func TestPineHistoryIgnoresStaleNetworkPage(t *testing.T) {
	for _, mode := range []string{"generation", "oldest", "replay", "renko", "empty chart", "cancel before", "cancel after"} {
		t.Run(mode, func(t *testing.T) {
			a, ind := pineHistoryApp(t, pineHistoryScript)
			a.atStart = true
			bars := pineHistoryBars()
			rt := &pineHistoryTransport{page: klineCacheTransport{bars: bars[:1000]}}
			a.bin.HTTP = &http.Client{Transport: rt}
			ctx, cancel := context.WithCancel(a.ctx)
			defer cancel()
			a.ctx = ctx
			var jobs, posts []func()
			a.spawn = func(fn func()) { jobs = append(jobs, fn) }
			a.postModel = func(fn func()) { posts = append(posts, fn) }
			tt := pineHistoryTester(a)
			defer tt.Close()
			requirePineHistoryError(t, a.seriesFor(ind))
			if len(jobs) != 1 {
				t.Fatalf("initial recovery jobs=%d", len(jobs))
			}
			if mode == "cancel before" {
				cancel()
			}
			jobs[0]()
			if len(posts) != 1 || mode == "cancel before" && len(rt.asks) != 0 || mode != "cancel before" && len(rt.asks) != 1 {
				t.Fatalf("network calls=%v posts=%d", rt.asks, len(posts))
			}
			switch mode {
			case "generation":
				a.gen++
			case "oldest":
				a.bars = slices.Clone(bars[900:])
			case "replay":
				a.replay.active, a.replay.full = true, a.bars
			case "renko":
				a.set.Chart.Type = "renko"
			case "empty chart":
				a.bars = nil
			case "cancel after":
				cancel()
			}
			before, view := slices.Clone(a.bars), a.view
			posts[0]()
			if !slices.Equal(a.bars, before) || a.view != view || mode == "generation" && !a.older || mode != "generation" && mode != "oldest" && a.older {
				t.Fatalf("stale page changed chart: bars=%d loading=%v", len(a.bars), a.older)
			}
			if mode == "oldest" && (!a.older || len(jobs) != 2 || a.pineHistoryFrom != a.bars[0].T) {
				t.Fatal("updated legend did not request history for the new oldest bar")
			}
		})
	}
}

func TestPineHistoryRecoversContinuousCache(t *testing.T) {
	a, ind := pineHistoryApp(t, pineHistoryScript)
	bars := pineHistoryBars()
	file := writePineHistoryCache(t, a, bars, []klineCoverage{{From: bars[0].T, To: bars[len(bars)-1].T}})
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	script, err := pine.Compile(pineHistoryScript)
	if err != nil {
		t.Fatal(err)
	}
	full := script.Run(nil, bars, ind.Params, 0, pine.Env{})
	if full.Err != nil {
		t.Fatalf("full history fails: %v", full.Err)
	}
	var jobs, posts []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	a.postModel = func(fn func()) { posts = append(posts, fn) }
	a.view.offset = -20
	a.scale = prices{manual: true, lo: 80, hi: 120}
	view, scale, params := a.view, a.scale, slices.Clone(ind.Params)
	shared := &feedPage{bars: a.bars}
	peer := &cell{symbol: a.symbol, interval: a.interval, bars: shared.bars, feedPage: shared}
	a.feedPage = shared
	a.cells = append(a.cells, peer)
	tt := pineHistoryTester(a)
	defer tt.Close()
	a.cell.repaintData()
	tt.Frame()
	requirePineHistoryError(t, a.seriesFor(ind))
	if len(jobs) != 1 || !a.older {
		t.Fatalf("recovery jobs=%d loading=%v", len(jobs), a.older)
	}
	jobs[0]()
	if len(posts) != 1 || len(a.bars) != 1000 {
		t.Fatalf("background mutated chart: posts=%d bars=%d", len(posts), len(a.bars))
	}
	a.bars[len(a.bars)-1].C = 100.5
	a.bars[len(a.bars)-1].V = 555
	live := slices.Clone(a.bars)
	a.setActive(1)
	posts[0]()
	owner := a.cells[0]
	a.on(owner, func() {
		tt.Frame()
		s := a.seriesFor(ind)
		if s.vm.Err != nil || s.from != 0 || math.IsNaN(s.at(0, len(a.bars)-1)) {
			t.Fatalf("history was not recomputed: error=%v from=%d", s.vm.Err, s.from)
		}
		if strings.Contains(strings.Join(tt.Texts(), "\n"), "运行出错") {
			t.Fatal("recovered indicator still displays a runtime error")
		}
		if len(a.bars) != len(bars) || !slices.Equal(a.bars[1000:], live) || a.older || a.atStart {
			t.Fatalf("recovered history changed live tail: bars=%d loading=%v atStart=%v", len(a.bars), a.older, a.atStart)
		}
		if a.view != view || a.scale != scale || !slices.Equal(ind.Params, params) {
			t.Fatalf("recovery changed view, scale or inputs: view=%+v scale=%+v inputs=%v", a.view, a.scale, ind.Params)
		}
		env, _ := a.pineEnv()
		want := script.Run(nil, a.bars, ind.Params, 0, env)
		last := len(a.bars) - 1
		if want.Err != nil || s.at(0, last) != want.Plots[0][last] || s.at(1, last) != want.Plots[1][last] {
			t.Fatalf("recovery differs from a full run: error=%v plots=%v", want.Err, s.out)
		}
		if a.feedPage == shared || !slices.Equal(a.feedPage.bars, a.bars) {
			t.Fatal("recovery retained the shared feed page")
		}
	})
	if peer.feedPage != shared || !slices.Equal(peer.bars, live) || len(shared.bars) != 1000 || a.cell != peer {
		t.Fatal("recovery changed the other chart or active cell")
	}
	after, err := os.ReadFile(file)
	if err != nil || !slices.Equal(before, after) {
		t.Fatalf("recovery wrote the cache: %v", err)
	}
}

func TestPineHistoryKeepsErrorWithoutContinuousCache(t *testing.T) {
	for _, mode := range []string{"missing", "gap", "short"} {
		t.Run(mode, func(t *testing.T) {
			a, ind := pineHistoryApp(t, pineHistoryScript)
			bars := pineHistoryBars()
			if mode == "gap" {
				writePineHistoryCache(t, a, bars, []klineCoverage{{From: bars[0].T, To: bars[999].T}, {From: bars[1000].T, To: bars[len(bars)-1].T}})
			} else if mode == "short" {
				writePineHistoryCache(t, a, bars[1000:], []klineCoverage{{From: bars[1000].T, To: bars[len(bars)-1].T}})
			}
			var jobs []func()
			a.spawn = func(fn func()) { jobs = append(jobs, fn) }
			tt := pineHistoryTester(a)
			defer tt.Close()
			requirePineHistoryError(t, a.seriesFor(ind))
			if len(jobs) != 1 {
				t.Fatalf("initial recovery jobs=%d", len(jobs))
			}
			jobs[0]()
			for range 4 {
				tt.Frame()
				requirePineHistoryError(t, a.seriesFor(ind))
			}
			if len(jobs) != 1 || len(a.bars) != 1000 || a.older || a.atStart {
				t.Fatalf("failed recovery retried or changed history: jobs=%d bars=%d loading=%v atStart=%v", len(jobs), len(a.bars), a.older, a.atStart)
			}
		})
	}
}

func TestPineHistorySkipsReplayStrategyAndOtherErrors(t *testing.T) {
	for _, mode := range []string{"replay", "strategy", "other error", "first bar", "renko"} {
		t.Run(mode, func(t *testing.T) {
			src := pineHistoryScript
			if mode == "strategy" {
				src = strings.Replace(src, "indicator(", "strategy(", 1)
			} else if mode == "other error" {
				src = "//@version=6\nindicator(\"Other error\")\nruntime.error(\"array out of bounds\")\nplot(close)"
			} else if mode == "first bar" {
				src = strings.Replace(pineHistoryInvalidScript, "barstate.islast", "barstate.isfirst", 1)
			}
			a, ind := pineHistoryApp(t, src)
			if mode == "renko" {
				a.set.Chart.Type = "renko"
			}
			if mode == "replay" {
				a.replay.active, a.replay.full = true, a.bars
			}
			jobs := 0
			a.spawn = func(func()) { jobs++ }
			tt := pineHistoryTester(a)
			defer tt.Close()
			if a.seriesFor(ind).vm.Err == nil || jobs != 0 || a.older {
				t.Fatalf("excluded script recovered: jobs=%d loading=%v", jobs, a.older)
			}
		})
	}
}

func TestPineHistoryWaitsForOlderRequest(t *testing.T) {
	a, ind := pineHistoryApp(t, pineHistoryScript)
	a.older = true
	var jobs []func()
	a.spawn = func(fn func()) { jobs = append(jobs, fn) }
	tt := pineHistoryTester(a)
	defer tt.Close()
	requirePineHistoryError(t, a.seriesFor(ind))
	if len(jobs) != 0 {
		t.Fatalf("concurrent history jobs=%d", len(jobs))
	}
	a.older = false
	requirePineHistoryError(t, a.seriesFor(ind))
	if len(jobs) != 1 || !a.older {
		t.Fatalf("recovery was suppressed after pagination: jobs=%d loading=%v", len(jobs), a.older)
	}
}

func TestPineHistoryIgnoresStaleCallback(t *testing.T) {
	for _, mode := range []string{"generation", "oldest", "replay"} {
		t.Run(mode, func(t *testing.T) {
			a, ind := pineHistoryApp(t, pineHistoryScript)
			bars := pineHistoryBars()
			writePineHistoryCache(t, a, bars, []klineCoverage{{From: bars[0].T, To: bars[len(bars)-1].T}})
			var jobs, posts []func()
			a.spawn = func(fn func()) { jobs = append(jobs, fn) }
			a.postModel = func(fn func()) { posts = append(posts, fn) }
			tt := pineHistoryTester(a)
			defer tt.Close()
			requirePineHistoryError(t, a.seriesFor(ind))
			if len(jobs) != 1 {
				t.Fatalf("recovery jobs=%d", len(jobs))
			}
			jobs[0]()
			if len(posts) != 1 {
				t.Fatalf("recovery posts=%d", len(posts))
			}
			switch mode {
			case "generation":
				a.gen++
			case "oldest":
				a.bars = slices.Clone(bars[900:])
			case "replay":
				a.replay.active, a.replay.full = true, a.bars
			}
			before := slices.Clone(a.bars)
			posts[0]()
			if !reflect.DeepEqual(a.bars, before) || mode == "generation" && !a.older || mode != "generation" && mode != "oldest" && a.older {
				t.Fatalf("stale callback changed chart: bars=%d loading=%v", len(a.bars), a.older)
			}
			if mode == "oldest" && (!a.older || len(jobs) != 2 || a.pineHistoryFrom != a.bars[0].T) {
				t.Fatal("updated legend did not request history for the new oldest bar")
			}
		})
	}
}

func TestCachedHistoryBeforeUsesOnlyConnectedCoverage(t *testing.T) {
	for _, tc := range []struct {
		name     string
		coverage []klineCoverage
		start    int
	}{
		{"continuous", []klineCoverage{{From: 100, To: 500}}, 0},
		{"adjacent", []klineCoverage{{From: 301, To: 500}, {From: 100, To: 300}}, 0},
		{"overlapping", []klineCoverage{{From: 300, To: 500}, {From: 200, To: 400}, {From: 100, To: 250}}, 0},
		{"gap", []klineCoverage{{From: 100, To: 299}, {From: 300, To: 350}, {From: 400, To: 500}}, 3},
		{"before outside coverage", []klineCoverage{{From: 100, To: 399}}, 4},
		{"no coverage", nil, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp()
			a.icons.dir = t.TempDir()
			bars := make([]market.Bar, 5)
			for i := range bars {
				bars[i] = market.Bar{T: int64(i+1) * 100, O: 10, H: 12, L: 8, C: 11, V: 1}
			}
			file := writePineHistoryCache(t, a, bars, tc.coverage)
			before, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			source, kind, profile := a.klineProfile(a.symbol)
			key := klineCacheKey{Source: source, Market: kind, Symbol: a.symbol, Interval: a.interval, Profile: profile}
			// An absent underlying Feed makes any network fallback fail this test.
			f := &cachedBarFeed{cache: &a.klines, root: filepath.Join(a.icons.dir, "klines"), identity: key}
			got := f.CachedHistoryBefore(context.Background(), a.symbol, a.interval, 500)
			if !slices.Equal(got, bars[tc.start:4]) {
				t.Fatalf("history=%v, want %v", got, bars[tc.start:4])
			}
			if len(got) > 0 {
				got[0].C = 99
				if again := f.CachedHistoryBefore(context.Background(), a.symbol, a.interval, 500); !slices.Equal(again, bars[tc.start:4]) {
					t.Fatal("returned bars alias the cached snapshot")
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if got := f.CachedHistoryBefore(ctx, a.symbol, a.interval, 500); len(got) != 0 {
				t.Fatalf("canceled read returned %d bars", len(got))
			}
			after, err := os.ReadFile(file)
			if err != nil || !slices.Equal(before, after) {
				t.Fatalf("cache changed after history read: %v", err)
			}
		})
	}
}

func TestCachedHistoryBeforeDoesNotTrimLargeCache(t *testing.T) {
	a := testApp()
	a.icons.dir = t.TempDir()
	bars := pineHistoryBars()
	file := writePineHistoryCache(t, a, bars, []klineCoverage{{From: bars[0].T, To: bars[len(bars)-1].T}})
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	a.klines.limit.Store(1)
	a.klines.policy.members = map[string]bool{a.symbol: true}
	source, kind, profile := a.klineProfile(a.symbol)
	key := klineCacheKey{Source: source, Market: kind, Symbol: a.symbol, Interval: a.interval, Profile: profile}
	f := &cachedBarFeed{cache: &a.klines, root: filepath.Join(a.icons.dir, "klines"), identity: key}
	if got := f.CachedHistoryBefore(context.Background(), a.symbol, a.interval, bars[1000].T); !slices.Equal(got, bars[:1000]) {
		t.Fatalf("large history was trimmed to %d bars", len(got))
	}
	after, err := os.ReadFile(file)
	if err != nil || !slices.Equal(before, after) {
		t.Fatalf("large cache changed during recovery: %v", err)
	}
}
