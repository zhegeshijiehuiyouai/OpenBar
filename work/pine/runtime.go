package pine

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// LogEntry is what log.info, log.warning or log.error wrote, on a bar.
type LogEntry struct {
	Bar   int
	Level string // "info", "warning" or "error"
	Msg   string
}

// maxLogs are the newest log entries a run keeps.
const maxLogs = 500

func formatText(m *Machine, format string, args []cx) string {
	return formatMessage(m, format, args, "#,###.###")
}

func formatMessage(m *Machine, format string, args []cx, defaultNumber string) string {
	type value struct {
		text   string
		number float64
	}
	values := make([]value, len(args))
	for j, v := range args {
		switch v.k {
		case kStr:
			values[j].text = v.s(m)
		case kFloat:
			values[j].number = v.f(m)
		}
	}
	fail := func(reason string) {
		panic(&RunError{Bar: m.i, Msg: "str.format: " + reason})
	}
	var out strings.Builder
	quoted := false
	for i := 0; i < len(format); {
		switch ch := format[i]; {
		case ch == '\'':
			if i+1 < len(format) && format[i+1] == '\'' {
				out.WriteByte('\'')
				i += 2
			} else {
				quoted = !quoted
				i++
			}
		case quoted:
			out.WriteByte(ch)
			i++
		case ch == '}':
			fail("unbalanced closing brace")
		case ch == '{':
			end, innerQuote := i+1, false
			for ; end < len(format); end++ {
				if format[end] == '\'' {
					if end+1 < len(format) && format[end+1] == '\'' {
						end++
					} else {
						innerQuote = !innerQuote
					}
				} else if !innerQuote && format[end] == '}' {
					break
				}
			}
			if end == len(format) {
				fail("unbalanced opening brace")
			}
			parts := strings.SplitN(format[i+1:end], ",", 3)
			index := strings.TrimSpace(parts[0])
			if index == "" || strings.IndexFunc(index, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
				fail("invalid argument index")
			}
			j, err := strconv.Atoi(index)
			if err != nil {
				fail("argument index is too large")
			}
			if len(parts) > 1 && strings.TrimSpace(parts[1]) != "number" {
				fail("unsupported format type: " + parts[1])
			}
			pattern := defaultNumber
			if len(parts) > 1 {
				pattern = "#,###.###"
			}
			if len(parts) == 3 {
				pattern = strings.TrimSpace(parts[2])
			}
			if j >= len(args) || !given(args[j]) {
				out.WriteString(format[i : end+1])
			} else if args[j].k == kFloat {
				if pattern == "" && len(parts) == 1 {
					out.WriteString(numText(values[j].number))
					i = end + 1
					continue
				}
				text, err := formatNumber(values[j].number, pattern)
				if err != nil {
					fail(err.Error())
				}
				out.WriteString(text)
			} else if len(parts) > 1 {
				fail("number format requires a numeric argument")
			} else {
				out.WriteString(values[j].text)
			}
			i = end + 1
		default:
			out.WriteByte(ch)
			i++
		}
	}
	return out.String()
}

// formatNumber supports decimal patterns, quoted affixes, and one percent token.
// Other DecimalFormat syntax is rejected rather than rendered approximately.
func formatNumber(v float64, pattern string) (string, error) {
	switch pattern {
	case "integer":
		pattern = "#,###"
	case "currency":
		pattern = "'$'#,###.00"
	case "percent":
		pattern = "#,###%"
	}
	invalid := func() (string, error) {
		return "", fmt.Errorf("unsupported number pattern %q", pattern)
	}
	var prefix, digits, suffix strings.Builder
	quoted, started, ended, percent := false, false, false, false
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		literal := quoted
		if ch == '\'' {
			if i+1 < len(pattern) && pattern[i+1] == '\'' {
				i++
				literal = true
			} else {
				quoted = !quoted
				continue
			}
		}
		if !literal && strings.ContainsRune("#0.,", rune(ch)) {
			if ended {
				return invalid()
			}
			started = true
			digits.WriteByte(ch)
			continue
		}
		if !literal {
			if ch != '%' || percent {
				return invalid()
			}
			percent = true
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
	whole, fraction, decimal := strings.Cut(digits.String(), ".")
	if strings.ContainsAny(fraction, ".,") || strings.HasSuffix(whole, ",") || strings.Contains(whole, ",,") {
		return invalid()
	}
	group := strings.Contains(whole, ",")
	whole = strings.ReplaceAll(whole, ",", "")
	if whole == "" && fraction == "" {
		return invalid()
	}
	minWhole, minFraction := strings.Count(whole, "0"), strings.Count(fraction, "0")
	if strings.Contains(strings.TrimLeft(whole, "#"), "#") || strings.Contains(strings.TrimLeft(fraction, "0"), "0") || len(fraction) > 100 || minWhole > 100 {
		return invalid()
	}
	if math.IsNaN(v) {
		return "NaN", nil
	}
	if percent {
		v *= 100
	}
	if math.IsInf(v, 0) {
		return "", fmt.Errorf("number format requires a finite value")
	}
	negative := math.Signbit(v)
	text := strconv.FormatFloat(math.Abs(v), 'f', len(fraction), 64)
	integer, frac, _ := strings.Cut(text, ".")
	if len(integer) < minWhole {
		integer = strings.Repeat("0", minWhole-len(integer)) + integer
	}
	if group {
		var grouped strings.Builder
		for i := range len(integer) {
			if i > 0 && (len(integer)-i)%3 == 0 {
				grouped.WriteByte(',')
			}
			grouped.WriteByte(integer[i])
		}
		integer = grouped.String()
	}
	for len(frac) > minFraction && frac[len(frac)-1] == '0' {
		frac = frac[:len(frac)-1]
	}
	text = prefix.String() + integer
	if frac != "" || decimal && fraction == "" {
		text += "." + frac
	}
	text += suffix.String()
	if negative {
		text = "-" + text
	}
	return text, nil
}

func init() {
	builtinFuncs["runtime.error"] = &bfn{params: []string{"message"}, compile: func(c *compiler, a []cx, x *callX) (cx, error) {
		if !given(a[0]) || a[0].k != kStr {
			return cx{}, errAt(x.t, "runtime.error 要一段文字，说出了什么错")
		}
		msg := a[0].s
		return cx{k: kVoid, f: func(m *Machine) float64 {
			panic(&RunError{Bar: m.i, Msg: msg(m)})
		}}, nil
	}}
	for _, level := range []string{"info", "warning", "error"} {
		builtinFuncs["log."+level] = &bfn{params: []string{"message", "arg…"}, compile: func(c *compiler, a []cx, x *callX) (cx, error) {
			if !given(a[0]) || a[0].k != kStr {
				return cx{}, errAt(x.t, "%s 的第一个参数要是文字", x.fn)
			}
			format, args := a[0].s, a[1:]
			return cx{k: kVoid, f: func(m *Machine) float64 {
				text := format(m)
				if len(args) > 0 && given(args[0]) {
					text = formatMessage(m, text, args, "")
				}
				m.Logs = append(m.Logs, LogEntry{Bar: m.i, Level: level, Msg: text})
				if len(m.Logs) > maxLogs {
					m.Logs = m.Logs[len(m.Logs)-maxLogs:]
				}
				return nan
			}}, nil
		}}
	}
}
