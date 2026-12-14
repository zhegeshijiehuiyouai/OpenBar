package pine

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The number patterns str.format's {0,number,…} and str.tostring's format
// take, as Java's DecimalFormat: 0 a digit always shown, # one shown when
// there is one, . the decimal point, , the grouping, % times 100 and ‰
// times 1000 with their sign, other characters as they are. Unlike Java, a
// number under 1 keeps its 0 before the point, as TradingView shows it.

// messageStyles are the named styles of str.format's number placeholders.
var messageStyles = map[string]string{"": "#,##0.###", "integer": "#,##0", "percent": "#,##0%", "currency": "$#,##0.00"}

// patternText is v written by pattern.
func patternText(v float64, pattern string) string {
	positive, _, _ := strings.Cut(pattern, ";")
	text, err := decimalText(v, positive)
	if err != nil {
		return positive
	}
	return text
}

func decimalText(v float64, pattern string) (string, error) {
	invalid := func() (string, error) {
		return "", fmt.Errorf("unsupported number pattern %q", pattern)
	}
	var prefix, body, suffix strings.Builder
	quoted, started, ended := false, false, false
	multiplier := 1.0
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		if ch == '\'' {
			if i+1 < len(pattern) && pattern[i+1] == '\'' {
				i++
			} else {
				quoted = !quoted
				continue
			}
		} else if !quoted {
			switch {
			case strings.ContainsRune("#0.,", rune(ch)):
				if ended {
					return invalid()
				}
				started = true
				body.WriteByte(ch)
				continue
			case ch == '%' || strings.HasPrefix(pattern[i:], "‰"):
				if multiplier != 1 {
					return invalid()
				}
				multiplier = 100
				if ch != '%' {
					multiplier = 1000
				}
			case ch == ';':
				return invalid()
			}
		}
		if started {
			ended = true
			suffix.WriteByte(ch)
		} else {
			prefix.WriteByte(ch)
		}
	}
	if quoted || !started {
		return invalid()
	}
	whole, fraction, decimal := strings.Cut(body.String(), ".")
	if strings.ContainsAny(fraction, ".,") || strings.HasSuffix(whole, ",") || strings.Contains(whole, ",,") {
		return invalid()
	}
	group := 0
	if i := strings.LastIndexByte(whole, ','); i >= 0 {
		group = len(whole) - i - 1
	}
	whole = strings.ReplaceAll(whole, ",", "")
	if whole == "" && fraction == "" {
		return invalid()
	}
	minInt, minFrac := strings.Count(whole, "0"), strings.Count(fraction, "0")
	if strings.Contains(strings.TrimLeft(whole, "#"), "#") || strings.Contains(strings.TrimLeft(fraction, "0"), "0") || len(fraction) > 100 || minInt > 100 {
		return invalid()
	}
	if math.IsNaN(v) {
		return "NaN", nil
	}
	v *= multiplier
	if math.IsInf(v, 0) {
		return invalid()
	}
	maxFrac := len(fraction)
	digits := strconv.FormatFloat(math.Abs(v), 'f', maxFrac, 64)
	intPart, fracPart, _ := strings.Cut(digits, ".")
	for len(fracPart) > minFrac && strings.HasSuffix(fracPart, "0") {
		fracPart = fracPart[:len(fracPart)-1]
	}
	if len(intPart) < minInt {
		intPart = strings.Repeat("0", minInt-len(intPart)) + intPart
	}
	if group > 0 {
		var b strings.Builder
		for i, d := range intPart {
			if i > 0 && (len(intPart)-i)%group == 0 {
				b.WriteByte(',')
			}
			b.WriteRune(d)
		}
		intPart = b.String()
	}
	text := prefix.String() + intPart
	if fracPart != "" || decimal && fraction == "" {
		text += "." + fracPart
	}
	if v < 0 && strings.Trim(intPart+fracPart, "0,") != "" { // rounded to nothing: no minus
		text = "-" + text
	}
	return text + suffix.String(), nil
}

// formatNumber is str.tostring's v in format: a pattern, or one of the
// format.* kinds. tick is the market's, for format.mintick.
func formatNumber(v float64, format string, tick float64) string {
	switch format {
	case "", "inherit", "price":
		return numText(v)
	case "mintick":
		if math.IsNaN(v) {
			return "NaN"
		}
		d := max(0, int(math.Ceil(-math.Log10(tick)-1e-9)))
		return strconv.FormatFloat(math.Round(v/tick)*tick, 'f', d, 64)
	case "percent": // not times 100: 85.68 is 85.68%
		return patternText(v, "0.00") + "%"
	case "volume":
		for _, u := range []struct {
			size float64
			unit string
		}{{1e9, "B"}, {1e6, "M"}, {1e3, "K"}} {
			if math.Abs(v) >= u.size {
				return patternText(v/u.size, "0.###") + u.unit
			}
		}
		return patternText(v, "0")
	}
	return patternText(v, format)
}
