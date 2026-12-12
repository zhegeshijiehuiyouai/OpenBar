package market

import (
	"context"
	"math"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestTDXLive(t *testing.T) {
	if os.Getenv("CANDLE_LIVE") != "1" {
		t.Skip("CANDLE_LIVE=1 enables public minute-history requests")
	}
	sym := os.Getenv("CANDLE_TDX_SYMBOL")
	if sym == "" {
		sym = "SSE:600795"
	}
	in, ok := InstrumentOf(sym)
	if !ok || in.Loc != shanghai {
		t.Fatalf("not an A-share market: %s", sym)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = SystemProxy
	e := Eastmoney{HTTP: &http.Client{Transport: tr, Timeout: 15 * time.Second}, MinuteHistory: true}
	end, total := int64(0), 0
	var first, last Bar
	for page := 0; page < 80; page++ {
		bars, err := e.tdxKlines(ctx, in, end, 1000)
		if err != nil || len(bars) == 0 && total == 0 {
			t.Fatalf("%s page %d: %d bars, %v", sym, page, len(bars), err)
		}
		for i, b := range bars {
			if i > 0 && b.T <= bars[i-1].T || end != 0 && b.T > end || math.IsNaN(b.C) || b.V < 0 {
				t.Fatalf("invalid %s page %d bar %d: %+v", sym, page, i, b)
			}
		}
		if len(bars) > 0 {
			first = bars[0]
			if total == 0 {
				last = bars[len(bars)-1]
			}
			end = first.T - 1
			total += len(bars)
		}
		if len(bars) < 1000 {
			break
		}
	}
	show := func(b Bar) string { return time.UnixMilli(b.T).In(in.Loc).Format("2006-01-02 15:04") }
	t.Logf("TDX %s: %d genuine 1m bars, %s .. %s", sym, total, show(first), show(last))
	if total < 1000 {
		t.Fatal("too little history to verify pagination")
	}
	page, err := e.Klines(ctx, sym, "1m", first.T+999*60_000, 1000)
	if err != nil || len(page) == 0 || page[0].T < first.T {
		t.Fatalf("integrated older-history feed: %d bars, %v", len(page), err)
	}
	t.Logf("Eastmoney/Tencent/TDX fallback: %d bars, %s .. %s", len(page), show(page[0]), show(page[len(page)-1]))
}
