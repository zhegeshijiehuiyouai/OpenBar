package main

import (
	"fmt"
	"strings"

	"candle/lang"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type klineCacheView struct {
	rows     []klineCacheRow
	loading  bool
	err      string
	confirm  *klineCacheIdentity
	revision int
}

func (a *application) refreshKlineCache() {
	if a.klineView.loading {
		return
	}
	a.syncKlinePolicy()
	a.klineView.loading = true
	a.klineView.confirm = nil
	a.klineView.revision++
	a.spawn(func() {
		rows, err := a.klines.scan()
		a.post(func() {
			a.klineView.rows, a.klineView.loading, a.klineView.err = rows, false, ""
			if err != nil {
				a.klineView.err = err.Error()
			}
			a.klineView.revision++
		})
	})
}

func (a *application) clearKlineCache(id klineCacheIdentity) {
	if a.klineView.loading {
		return
	}
	a.klineView.loading = true
	a.klineView.confirm = nil
	a.klineView.revision++
	a.publishUI()
	a.spawn(func() {
		err := a.klines.clear(id)
		a.post(func() {
			a.klineView.loading = false
			if err != nil {
				a.klineView.err = err.Error()
				a.klineView.revision++
				return
			}
			a.notify(lang.T("缓存已清理，立即生效"), id.Symbol)
			a.refreshKlineCache()
		})
	})
}

func (a *application) klineCachePage(t *ui.Theme, k palette) {
	section(t, "缓存管理")
	sectionNote(t, "仅自选列表中的标的保存K线。移出所有列表后保留24小时，重新加入会取消清理。")
	sectionNote(t, "清理立即生效，不受设置确认或取消影响。重新打开自选标的可重新缓存。")
	revision := modelValue(a, func() int { return a.klineView.revision })
	ui.DynamicOn(revision.Get, func(int) {
		v := a.klineView
		ui.Button(lang.T("刷新缓存列表")).Key("kline-cache-refresh").OnClick(func() { a.refreshKlineCache(); a.publishUI() })
		if v.loading {
			ui.Text(lang.T("正在读取缓存…")).Style(s.FontSize(13), s.TextColor(t.TextMuted))
			return
		}
		if v.err != "" {
			ui.Text(lang.T("缓存读取或清理失败，请重试")).Style(s.FontSize(13), s.TextColor(k.down))
			ui.Text(v.err).Style(s.FontSize(11), s.TextColor(t.TextMuted))
		}
		var total int64
		for _, r := range v.rows {
			total += r.Bytes
		}
		ui.Text(lang.F("%d 个标的，共 %s", len(v.rows), klineBytes(total))).Style(s.FontSize(13), s.Margin(10, 0))
		if len(v.rows) == 0 {
			ui.Text(lang.T("暂无K线缓存")).Style(s.FontSize(13), s.TextColor(t.TextMuted))
		}
		for _, r := range v.rows {
			id := r.Identity
			ui.Column().Key(id.dir("")).Style(s.Width(s.Fill), s.Padding(12, 0), s.Gap(6), s.BorderWidth(0, 0, 1, 0), s.BorderColor(k.line)).Children(func() {
				ui.Text(id.Symbol).Style(s.FontSize(14), s.FontWeight(600))
				ui.Text(id.Source+" / "+id.Market).Style(s.FontSize(12), s.TextColor(t.TextMuted))
				periods := make([]string, 0, len(r.Intervals))
				for _, period := range r.Intervals {
					periods = append(periods, klinePeriodName(period))
				}
				ui.Text(lang.F("%s · %d 个周期：%s", klineBytes(r.Bytes), len(r.Intervals), strings.Join(periods, ", "))).Style(s.FontSize(12))
				status := lang.T("自选中")
				if !r.Watched {
					status = lang.T("清理时间待确认")
					if !r.Deadline.IsZero() {
						status = lang.F("移出自选，清理时间：%s", r.Deadline.Local().Format("2006-01-02 15:04:05 MST"))
					}
				}
				ui.Text(status).Style(s.FontSize(12), s.TextColor(t.TextMuted))
				if v.confirm != nil && *v.confirm == id {
					ui.Text(lang.T("清理此标的所有周期和数据配置的缓存？")).Style(s.FontSize(12))
					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.Button(lang.T("取消清理")).OnClick(func() { a.klineView.confirm = nil; a.klineView.revision++; a.publishUI() })
						ui.Button(lang.T("确认清理")).OnClick(func() { a.clearKlineCache(id) })
					})
				} else {
					ui.Button(lang.T("清理缓存")).Label(lang.F("清理 %s 缓存", id.Symbol)).OnClick(func() { a.klineView.confirm = &id; a.klineView.revision++; a.publishUI() })
				}
			})
		}
	})
}

func klinePeriodName(part string) string {
	n, unit, ok := strings.Cut(part, "-")
	if ok {
		suffix := map[string]string{"minute": "m", "hour": "h", "day": "d", "week": "w", "month": "M"}[unit]
		if iv, valid := intervalOf(n + suffix); suffix != "" && valid {
			return iv.name()
		}
	}
	return part
}

func klineBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
}
