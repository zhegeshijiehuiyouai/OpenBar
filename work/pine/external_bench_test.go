package pine

import (
	"fmt"
	"math/rand/v2"
	"os"
	"testing"

	"candle/market"
)

// OPENBAR_PINE_BENCH_FILE selects a local script without copying it into Git.
func BenchmarkExternalPine(b *testing.B) {
	path := os.Getenv("OPENBAR_PINE_BENCH_FILE")
	if path == "" {
		b.Skip("set OPENBAR_PINE_BENCH_FILE to a Pine script")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	s, err := Compile(string(src))
	if err != nil {
		b.Fatal(err)
	}
	for _, n := range []int{3000, 10000, 30000} {
		for _, period := range []int64{60, 5} {
			for _, mode := range []string{"history", "tick"} {
				b.Run(fmt.Sprintf("%d/%dm/%s", n, period, mode), func(b *testing.B) {
					bars := externalBenchBars(n, period*60000)
					env := Env{Period: fmt.Sprint(period), IntervalMs: period * 60000, Ticker: "BTCUSDT", Tick: .01}
					m := s.Run(nil, bars, nil, 0, env)
					if m.Err != nil {
						b.Fatal(m.Err)
					}
					b.ReportAllocs()
					for b.Loop() {
						if mode == "history" {
							m = s.Run(nil, bars, nil, 0, env)
						} else {
							bars[n-1].C += .01
							m = s.Run(m, bars, nil, n-1, env)
						}
						if m.Err != nil || m.Bars() != n || len(m.Plots) == 0 {
							b.Fatalf("bars=%d error=%v", m.Bars(), m.Err)
						}
					}
				})
			}
		}
	}
}

func externalBenchBars(n int, interval int64) []market.Bar {
	r := rand.New(rand.NewPCG(1, 2))
	bars := make([]market.Bar, n)
	price := 80000.0
	for i := range bars {
		o := price
		c := o * (1 + (r.Float64()-.5)*.012)
		bars[i] = market.Bar{T: int64(i) * interval, O: o, C: c,
			H: max(o, c) * (1 + r.Float64()*.004),
			L: min(o, c) * (1 - r.Float64()*.004), V: 200 + r.Float64()*1800}
		price = c
	}
	return bars
}

func TestExternalPineLiveParity(t *testing.T) {
	path := os.Getenv("OPENBAR_PINE_BENCH_FILE")
	if path == "" {
		t.Skip("set OPENBAR_PINE_BENCH_FILE to a Pine script")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Compile(string(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, period := range []int64{1, 5, 60} {
		t.Run(fmt.Sprint(period), func(t *testing.T) {
			bars := externalBenchBars(3005, period*60000)
			env := Env{Period: fmt.Sprint(period), IntervalMs: period * 60000, Tick: .01, Ticker: "BTCUSDT"}
			var m *Machine
			for n := 3000; n <= len(bars); n++ {
				for _, closed := range []bool{false, true} {
					env.LastClosed = closed
					bars[n-1].C += .125
					m = s.Run(m, bars[:n], nil, 0, env)
					compareMachines(t, m, s.Run(nil, bars[:n], nil, 0, env))
				}
			}
		})
	}
}
