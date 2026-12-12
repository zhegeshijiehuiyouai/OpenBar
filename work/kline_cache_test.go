package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"candle/market"
)

type klineCacheTransport struct {
	mu    sync.Mutex
	bars  []market.Bar
	asked []int
}

func (r *klineCacheTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	q := req.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	end, _ := strconv.ParseInt(q.Get("endTime"), 10, 64)
	r.mu.Lock()
	r.asked = append(r.asked, limit)
	bars := r.bars
	r.mu.Unlock()
	var rows [][]any
	for i := len(bars) - 1; i >= 0 && len(rows) < limit; i-- {
		bar := bars[i]
		if end > 0 && bar.T > end {
			continue
		}
		rows = append(rows, []any{bar.T, strconv.FormatFloat(bar.O, 'f', -1, 64), strconv.FormatFloat(bar.H, 'f', -1, 64), strconv.FormatFloat(bar.L, 'f', -1, 64), strconv.FormatFloat(bar.C, 'f', -1, 64), strconv.FormatFloat(bar.V, 'f', -1, 64), bar.T + 59_999, "0", 0, strconv.FormatFloat(bar.Buy, 'f', -1, 64), "0", "0"})
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	body, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body))), Header: http.Header{}, Request: req}, nil
}

func (r *klineCacheTransport) calls() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.asked)
}

func TestKlineCacheReusesPagesRefreshesTailAndHonorsDeletion(t *testing.T) {
	dir := t.TempDir()
	bars := fakeBars(2500, 60_000)
	rt := &klineCacheTransport{bars: bars}
	a := testApp()
	a.icons.dir = dir
	a.bin.HTTP = &http.Client{Transport: rt}
	got, err := a.barFeed("BTCUSDT").Klines(context.Background(), "BTCUSDT", "1m", 0, 1000)
	if err != nil || len(got) != 1000 || !reflect.DeepEqual(got, bars[1500:]) {
		t.Fatalf("first page = %d bars, %v", len(got), err)
	}
	key := klineCacheKey{Source: "Binance", Market: "spot", Symbol: "BTCUSDT", Interval: "1m", Profile: "default"}
	file := key.path(filepath.Join(dir, "klines"))
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("human-readable cache file %q: %v", file, err)
	}
	if snapshot, ok := readKlineSnapshot(file, key); !ok || len(snapshot.Coverage) == 0 {
		t.Fatalf("newest page has no valid cache coverage: %+v, %v", snapshot, ok)
	}

	end := bars[1500].T - 1
	older, err := a.barFeed("BTCUSDT").Klines(context.Background(), "BTCUSDT", "1m", end, 1000)
	if err != nil || len(older) != 1000 || older[0].T != bars[500].T {
		t.Fatalf("older page begins at %d with %d bars, %v", firstBarTime(older), len(older), err)
	}
	tasks := rt.calls()
	if !reflect.DeepEqual(tasks, []int{1000, 1000}) {
		t.Fatalf("initial downloads = %v", tasks)
	}

	changed := slices.Clone(bars)
	changed[len(changed)-1].H += 7
	rt.mu.Lock()
	rt.bars = changed
	rt.asked = nil
	rt.mu.Unlock()
	second := testApp()
	second.icons.dir = dir
	second.bin.HTTP = &http.Client{Transport: rt}
	got, err = second.barFeed("BTCUSDT").Klines(context.Background(), "BTCUSDT", "1m", 0, 1000)
	if err != nil || len(got) != 1000 || got[len(got)-1].H != changed[len(changed)-1].H {
		t.Fatalf("refreshed chart tail = %d bars, last high %v, %v", len(got), got[len(got)-1].H, err)
	}
	if tasks = rt.calls(); !reflect.DeepEqual(tasks, []int{2}) {
		t.Fatalf("reopened chart downloaded %v; want a two-bar refresh", tasks)
	}

	third := testApp()
	third.icons.dir = dir
	third.bin.HTTP = &http.Client{Transport: rt}
	got, err = third.barFeed("BTCUSDT").Klines(context.Background(), "BTCUSDT", "1m", end, 1000)
	if err != nil || !reflect.DeepEqual(got, older) {
		t.Fatalf("reopened older page = %d bars, %v", len(got), err)
	}
	if tasks = rt.calls(); !reflect.DeepEqual(tasks, []int{2}) {
		t.Fatalf("cached history made requests %v; want only the latest refresh", tasks)
	}

	symbolDir := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	if err := os.RemoveAll(symbolDir); err != nil {
		t.Fatal(err)
	}
	rt.mu.Lock()
	rt.asked = nil
	rt.mu.Unlock()
	got, err = third.barFeed("BTCUSDT").Klines(context.Background(), "BTCUSDT", "1m", 0, 1000)
	if err != nil || len(got) != 1000 {
		t.Fatalf("page after deleting its folder = %d bars, %v", len(got), err)
	}
	if tasks = rt.calls(); !reflect.DeepEqual(tasks, []int{1000}) {
		t.Fatalf("deleted cache reused local bars; network requests = %v", tasks)
	}
}

func firstBarTime(bars []market.Bar) int64 {
	if len(bars) == 0 {
		return 0
	}
	return bars[0].T
}

func TestKlineCachePathsSeparateIntervalsAndProfiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "klines")
	minute := klineCacheKey{Source: "Binance", Market: "spot", Symbol: "BTC/USDT", Interval: "1m", Profile: "default"}
	month := minute
	month.Interval = "1M"
	raw := minute
	raw.Profile = "unadjusted"
	for _, key := range []klineCacheKey{minute, month, raw} {
		if got := key.path(root); !strings.HasPrefix(got, root+string(filepath.Separator)) {
			t.Fatalf("cache path escaped root: %q", got)
		}
	}
	if minute.path(root) == month.path(root) || minute.path(root) == raw.path(root) || !strings.Contains(minute.path(root), "1-minute") || !strings.Contains(month.path(root), "1-month") {
		t.Fatalf("interval or profile paths collide: %q, %q, %q", minute.path(root), month.path(root), raw.path(root))
	}
	upper := minute
	upper.Symbol = "BTC/Usdt"
	if upper.path(root) == minute.path(root) {
		t.Fatal("case-insensitive Windows symbol paths collide")
	}
}

func TestKlineCacheFeedRendersOfflineBars(t *testing.T) {
	dir := t.TempDir()
	bars := fakeBars(1000, 3_600_000)
	for i := range bars {
		bars[i].T += 100_000_000_000
	}
	rt := &klineCacheTransport{bars: bars}
	a := testApp()
	a.icons.dir = dir
	a.bin.HTTP = &http.Client{Transport: rt}
	bars, err := a.barFeed("BTCUSDT").Klines(context.Background(), "BTCUSDT", "1h", 0, 1000)
	if err != nil || len(bars) != 1000 {
		t.Fatalf("initial chart load = %d bars, %v", len(bars), err)
	}
	b := testApp()
	b.icons.dir = dir
	b.bin.HTTP = &http.Client{Transport: offlineHTTP.Transport}
	bars, err = b.barFeed("BTCUSDT").Klines(context.Background(), "BTCUSDT", "1h", 0, 1000)
	if err != nil || len(bars) != 1000 {
		key := klineCacheKey{Source: "Binance", Market: "spot", Symbol: "BTCUSDT", Interval: "1h", Profile: "default"}
		file := key.path(filepath.Join(dir, "klines"))
		snapshot, ok := readKlineSnapshot(file, key)
		t.Fatalf("offline chart load = %d bars, %v; cached %d, %v, coverage %v, file %q, calls %v", len(bars), err, len(snapshot.Bars), ok, snapshot.Coverage, file, rt.calls())
	}
	b.bars, b.loading = bars, false
	tt := newTester(b, true)
	if image := tt.Image(); image == nil || image.Bounds().Dx() == 0 || image.Bounds().Dy() == 0 {
		t.Fatal("cached chart did not render")
	}
}
