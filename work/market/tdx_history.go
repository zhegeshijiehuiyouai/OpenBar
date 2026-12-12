package market

import "context"

var tdxHistoryServers = []string{"110.41.147.114:7709", "124.70.199.56:7709", "180.153.18.170:7709"}

func (e Eastmoney) hasTDX() bool {
	return e.TDX != "" || e.MinuteHistory && e.His == "" && e.Push == ""
}

func (e Eastmoney) tdxKlines(ctx context.Context, in Instrument, end int64, limit int) ([]Bar, error) {
	servers := tdxHistoryServers
	if e.TDX != "" {
		servers = []string{e.TDX}
	}
	var last error
	var best []Bar
	for _, address := range servers {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		bars, err := tdxHistory(ctx, address, in, end, limit)
		if err != nil {
			last = err
			continue
		}
		if len(bars) >= limit {
			return bars, nil
		}
		if len(bars) > len(best) {
			best = bars
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if last != nil {
		return nil, last
	}
	return best, nil
}

func tdxHistory(ctx context.Context, address string, in Instrument, end int64, limit int) ([]Bar, error) {
	c, err := dialTDX(ctx, address)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	// Minute bars stay unadjusted, as Eastmoney's and Tencent's minutes do.
	bars, err := c.minutes(ctx, in, end, limit)
	if in.Index {
		// TDX's index volume is turnover divided by 100, not shares.
		for i := range bars {
			bars[i].V = 0
		}
	}
	return bars, err
}
