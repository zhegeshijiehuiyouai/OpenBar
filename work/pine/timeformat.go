package pine

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

func compileFormatTime(c *compiler, a []cx, x *callX) (cx, error) {
	params := []string{"time", "format", "timezone"}
	if err := need(x, a, params, "time"); err != nil {
		return cx{}, err
	}
	for i := 1; i < len(params); i++ {
		if given(a[i]) && a[i].k != kStr {
			return cx{}, errAt(a[i].tok, "%s 的参数 %s 要是文字", x.fn, params[i])
		}
	}
	return cx{k: kStr, s: func(m *Machine) string {
		value := a[0].f(m)
		pattern := "yyyy-MM-dd'T'HH:mm:ssZ"
		if given(a[1]) {
			pattern = a[1].s(m)
		}
		loc := m.env.Loc
		if given(a[2]) {
			zone := a[2].s(m)
			var err error
			loc, err = formatTimeLocation(zone)
			if err != nil {
				panic(&RunError{Bar: m.i, Msg: "str.format_time: " + err.Error()})
			}
		}
		// Pine formats na timestamps as the Unix epoch.
		if math.IsNaN(value) {
			value = 0
		}
		if math.IsInf(value, 0) || value < -0x1p63 || value >= 0x1p63 {
			panic(&RunError{Bar: m.i, Msg: "str.format_time: time is outside the supported millisecond range"})
		}
		text, err := formatTimeText(time.UnixMilli(int64(value)).In(loc), pattern)
		if err != nil {
			panic(&RunError{Bar: m.i, Msg: "str.format_time: " + err.Error()})
		}
		return text
	}}, nil
}

func formatTimeLocation(zone string) (*time.Location, error) {
	if zone == "UTC" || zone == "GMT" {
		return time.FixedZone(zone, 0), nil
	}
	if strings.HasPrefix(zone, "UTC+") || strings.HasPrefix(zone, "UTC-") || strings.HasPrefix(zone, "GMT+") || strings.HasPrefix(zone, "GMT-") {
		offset := zone[3:]
		invalid := func() (*time.Location, error) {
			return nil, fmt.Errorf("invalid timezone %q: expected UTC/GMT followed by + or - and H, HH, H:mm, HH:mm or HHmm", zone)
		}
		if len(offset) < 2 {
			return invalid()
		}
		digits := offset[1:]
		var hours, minutes string
		if h, m, ok := strings.Cut(digits, ":"); ok {
			if len(h) < 1 || len(h) > 2 || len(m) != 2 {
				return invalid()
			}
			hours, minutes = h, m
		} else {
			switch len(digits) {
			case 1, 2:
				hours, minutes = digits, "00"
			case 4:
				hours, minutes = digits[:2], digits[2:]
			default:
				return invalid()
			}
		}
		for _, ch := range hours + minutes {
			if ch < '0' || ch > '9' {
				return invalid()
			}
		}
		h, _ := strconv.Atoi(hours)
		mi, _ := strconv.Atoi(minutes)
		if h > 23 || mi > 59 {
			return invalid()
		}
		seconds := (h*60 + mi) * 60
		if offset[0] == '-' {
			seconds = -seconds
		}
		return time.FixedZone(zone, seconds), nil
	}
	if zone == "" || zone == "Local" {
		return nil, fmt.Errorf("invalid timezone %q: expected an IANA identifier or UTC/GMT offset", zone)
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q: %w", zone, err)
	}
	return loc, nil
}

func formatTimeText(at time.Time, pattern string) (string, error) {
	var out strings.Builder
	quoted := false
	for i := 0; i < len(pattern); {
		ch := pattern[i]
		if ch == '\'' {
			if i+1 < len(pattern) && pattern[i+1] == '\'' {
				out.WriteByte('\'')
				i += 2
			} else {
				quoted = !quoted
				i++
			}
			continue
		}
		if quoted || !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z') {
			out.WriteByte(ch)
			i++
			continue
		}
		end := i + 1
		for end < len(pattern) && pattern[end] == ch {
			end++
		}
		width := end - i
		number := -1
		switch ch {
		case 'y':
			number = at.Year()
			if width == 2 {
				number %= 100
			}
		case 'M':
			if width < 3 {
				number = int(at.Month())
			} else if width == 3 {
				out.WriteString(at.Month().String()[:3])
			} else {
				out.WriteString(at.Month().String())
			}
		case 'd':
			number = at.Day()
		case 'D':
			number = at.YearDay()
		case 'E':
			name := at.Weekday().String()
			if width < 4 {
				name = name[:3]
			}
			out.WriteString(name)
		case 'w':
			_, number = at.ISOWeek()
		case 'W':
			number = (at.Day()-1)/7 + 1
		case 'a':
			if at.Hour() < 12 {
				out.WriteString("AM")
			} else {
				out.WriteString("PM")
			}
		case 'h':
			number = (at.Hour()+11)%12 + 1
		case 'H':
			number = at.Hour()
		case 'm':
			number = at.Minute()
		case 's':
			number = at.Second()
		case 'S':
			number = at.Nanosecond() / 1_000_000
		case 'Z':
			out.WriteString(at.Format("-0700"))
		case 'z':
			if width >= 4 {
				return "", fmt.Errorf("unsupported format token %q: long timezone names are not supported; use z or Z", pattern[i:end])
			}
			name, _ := at.Zone()
			out.WriteString(name)
		default:
			return "", fmt.Errorf("unsupported format token %q", pattern[i:end])
		}
		if number >= 0 {
			text := strconv.Itoa(number)
			if width > len(text) {
				out.WriteString(strings.Repeat("0", width-len(text)))
			}
			out.WriteString(text)
		}
		i = end
	}
	if quoted {
		return "", fmt.Errorf("invalid format: unterminated quoted literal")
	}
	return out.String(), nil
}
