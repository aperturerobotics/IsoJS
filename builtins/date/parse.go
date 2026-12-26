package date

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Parse parses an ECMAScript date-time string (ISO-8601 first, then legacy fallback
// formats) using clock for local-time resolution when no zone is specified, and
// clips the result to the valid ECMAScript time range.
func Parse(s string, clock ClockProvider) float64 {
	if t, ok := parseISO(s, clock); ok {
		return TimeClip(t)
	}
	if t, ok := parseLegacy(strings.TrimSpace(s), clock); ok {
		return TimeClip(t)
	}
	return math.NaN()
}

func readDigits(s string, idx *int, n int) (int64, bool) {
	// Require n digits at idx, then read them and advance idx past them.
	if *idx+n > len(s) {
		return 0, false
	}
	var val int64
	for k := 0; k < n; k++ {
		c := s[*idx+k]
		if c < '0' || c > '9' {
			return 0, false
		}
		val = val*10 + int64(c-'0')
	}
	*idx += n
	return val, true
}

// parseISO parses the ECMAScript ISO-8601 date-time string format.
func parseISO(s string, clock ClockProvider) (float64, bool) {
	// Reject an empty string, then read the year as four digits, or as a sign and
	// six digits for an extended year.
	if len(s) == 0 {
		return 0, false
	}
	i := 0
	var year int64
	if s[0] == '+' || s[0] == '-' {
		neg := s[0] == '-'
		i = 1
		y, ok := readDigits(s, &i, 6)
		if !ok || (neg && y == 0) {
			return 0, false
		}
		if neg {
			year = -y
		} else {
			year = y
		}
	} else {
		y, ok := readDigits(s, &i, 4)
		if !ok {
			return 0, false
		}
		year = y
	}

	// Read the optional month and day, then check their ranges.
	month, dt := int64(1), int64(1)
	if i < len(s) && s[i] == '-' {
		i++
		m, ok := readDigits(s, &i, 2)
		if !ok {
			return 0, false
		}
		month = m
		if i < len(s) && s[i] == '-' {
			i++
			d, ok := readDigits(s, &i, 2)
			if !ok {
				return 0, false
			}
			dt = d
		}
	}
	if month < 1 || month > 12 || dt < 1 || dt > 31 {
		return 0, false
	}

	// Declare the time fields, with flags for a time and an explicit offset.
	var h, m, sec int64
	var ms float64
	hasOffset := false
	var offset float64
	hasTime := false

	// Read the time after the T, with optional seconds and a fraction, and then
	// the optional offset, or read a bare Z after a date.
	if i < len(s) && (s[i] == 'T' || s[i] == 't') {
		hasTime = true
		i++
		var ok bool
		h, ok = readDigits(s, &i, 2)
		if !ok || i >= len(s) || s[i] != ':' {
			return 0, false
		}
		i++
		m, ok = readDigits(s, &i, 2)
		if !ok {
			return 0, false
		}
		if i < len(s) && s[i] == ':' {
			i++
			sec, ok = readDigits(s, &i, 2)
			if !ok {
				return 0, false
			}
			if i < len(s) && s[i] == '.' {
				i++
				start := i
				for i < len(s) && s[i] >= '0' && s[i] <= '9' {
					i++
				}
				if i == start {
					return 0, false
				}
				// Take up to 3 fractional digits, right-padding with zeros to milliseconds.
				fracLen := i - start
				if fracLen > 3 {
					fracLen = 3
				}
				var msInt int64
				for k := 0; k < 3; k++ {
					msInt *= 10
					if k < fracLen {
						msInt += int64(s[start+k] - '0')
					}
				}
				ms = float64(msInt)
			}
		}
		if h > 24 || m > 59 || sec > 59 || (h == 24 && (m > 0 || sec > 0 || ms > 0)) {
			return 0, false
		}
		if i < len(s) {
			switch s[i] {
			case 'Z', 'z':
				hasOffset = true
				offset = 0
				i++
			case '+', '-':
				sign := 1.0
				if s[i] == '-' {
					sign = -1.0
				}
				i++
				oh, ok := readDigits(s, &i, 2)
				if !ok {
					return 0, false
				}
				if i < len(s) && s[i] == ':' {
					i++
				}
				om, ok := readDigits(s, &i, 2)
				if !ok || oh > 23 || om > 59 {
					return 0, false
				}
				hasOffset = true
				offset = sign * float64(oh*60+om) * msPerMinute
			}
		}
	} else if i < len(s) && (s[i] == 'Z' || s[i] == 'z') {
		hasOffset = true
		offset = 0
		i++
	}

	// Reject any text left after the date.
	if i != len(s) {
		return 0, false
	}

	// Build the time value, subtracting an explicit offset, and reading a date
	// with a time but no offset as local time.
	dayn := makeDay(float64(year), float64(month-1), float64(dt))
	t := makeDate(dayn, makeTime(float64(h), float64(m), float64(sec), ms))
	if hasOffset {
		return t - offset, true
	}
	if hasTime {
		return utc(t, clock), true
	}
	return t, true
}

type tokKind uint8

const (
	tokNum tokKind = iota
	tokWord
	tokSign
	tokPunct
)

type token struct {
	kind  tokKind
	num   int64
	width int
	word  string
	ch    byte
}

func tokenizeLegacy(s string) ([]token, bool) {
	return tokenizeLegacyInto(s, nil)
}

func tokenizeLegacyInto(s string, out []token) ([]token, bool) {
	// Split the string into number, word, sign and punctuation tokens directly
	// over UTF-8 bytes, skipping parenthesized comments and spaces.
	depth := 0
	for i := 0; i < len(s); {
		b := s[i]
		if depth > 0 {
			if b < utf8.RuneSelf {
				i++
				if b == '(' {
					depth++
				} else if b == ')' {
					depth--
				}
			} else {
				_, sz := utf8.DecodeRuneInString(s[i:])
				i += sz
			}
			continue
		}
		if b < utf8.RuneSelf {
			switch {
			case b == '(':
				depth = 1
				i++
			case b >= '0' && b <= '9':
				start := i
				var n int64
				overflow := false
				for i < len(s) && s[i] >= '0' && s[i] <= '9' {
					d := int64(s[i] - '0')
					if !overflow {
						if n > (math.MaxInt64-d)/10 {
							overflow = true
							n = math.MaxInt64
						} else {
							n = n*10 + d
						}
					}
					i++
				}
				out = append(out, token{kind: tokNum, num: n, width: i - start})
			case (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z'):
				start := i
				needsBuild := false
				for i < len(s) {
					c := s[i]
					if c < utf8.RuneSelf {
						if c >= 'a' && c <= 'z' {
							i++
							continue
						}
						if (c >= 'A' && c <= 'Z') || c == '.' {
							needsBuild = true
							i++
							continue
						}
						break
					}
					r, sz := utf8.DecodeRuneInString(s[i:])
					if !unicode.IsLetter(r) {
						break
					}
					i += sz
				}
				word := s[start:i]
				if needsBuild {
					var stack [32]byte
					buf := stack[:0]
					if len(word) > len(stack) {
						buf = make([]byte, 0, len(word))
					}
					for j := 0; j < len(word); j++ {
						c := word[j]
						if c == '.' {
							continue
						}
						if c >= 'A' && c <= 'Z' {
							c += 'a' - 'A'
						}
						buf = append(buf, c)
					}
					word = string(buf)
				}
				out = append(out, token{kind: tokWord, word: word})
			case b == '+' || b == '-':
				out = append(out, token{kind: tokSign, ch: b})
				i++
			case b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f' || b == ',':
				if b == ',' {
					out = append(out, token{kind: tokPunct, ch: ','})
				}
				i++
			case b == ':' || b == '/' || b == '.':
				out = append(out, token{kind: tokPunct, ch: b})
				i++
			default:
				return nil, false
			}
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		switch {
		case unicode.IsLetter(r):
			var wb strings.Builder
			for i < len(s) {
				r2, sz2 := utf8.DecodeRuneInString(s[i:])
				if !unicode.IsLetter(r2) && r2 != '.' {
					break
				}
				if r2 != '.' {
					if r2 >= 'A' && r2 <= 'Z' {
						wb.WriteByte(byte(r2 + ('a' - 'A')))
					} else {
						wb.WriteRune(r2)
					}
				}
				i += sz2
			}
			out = append(out, token{kind: tokWord, word: wb.String()})
		case unicode.IsSpace(r):
			i += sz
		default:
			return nil, false
		}
	}
	return out, true
}

var fullMonthNames = [12]string{
	"january", "february", "march", "april", "may", "june",
	"july", "august", "september", "october", "november", "december",
}

var fullWeekdayNames = [7]string{
	"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday",
}

func monthOf(w string) (int64, bool) {
	if len(w) < 3 {
		return 0, false
	}
	for i, name := range fullMonthNames {
		if strings.HasPrefix(name, w) {
			return int64(i), true
		}
	}
	return 0, false
}

func isWeekdayWord(w string) bool {
	if len(w) < 3 {
		return false
	}
	for _, name := range fullWeekdayNames {
		if strings.HasPrefix(name, w) {
			return true
		}
	}
	return false
}

func zoneWordOffset(w string) (int64, bool) {
	switch w {
	case "gmt", "utc", "ut", "z":
		return 0, true
	case "est":
		return -300, true
	case "edt":
		return -240, true
	case "cst":
		return -360, true
	case "cdt":
		return -300, true
	case "mst":
		return -420, true
	case "mdt":
		return -360, true
	case "pst":
		return -480, true
	case "pdt":
		return -420, true
	default:
		return 0, false
	}
}

func expandTwoDigitYear(y int64, width int) int64 {
	if width > 2 {
		return y
	}
	if y < 50 {
		return y + 2000
	}
	return y + 1900
}

// parseLegacy parses RFC 2822, Date.prototype.toString output, "Month D, YYYY",
// "M/D/YYYY", and similar legacy formats in local time unless a zone is given.
func parseLegacy(s string, clock ClockProvider) (float64, bool) {
	// Split the string into tokens.
	var tokBuf [16]token
	toks, ok := tokenizeLegacyInto(s, tokBuf[:0])
	if !ok {
		return 0, false
	}

	// Declare the date, time and offset fields, which stay nil until read, and the
	// bare numbers set aside.
	var year, month, dt *int64
	var h *int64
	var mi, sec, ms int64
	var pm *bool
	var offset *int64
	type numPair struct {
		n int64
		w int
	}
	var nums []numPair

	// Define helpers that read the token at an index as a number, a punctuation
	// mark, or a sign.
	numAt := func(idx int) (int64, int, bool) {
		if idx < len(toks) && toks[idx].kind == tokNum {
			return toks[idx].num, toks[idx].width, true
		}
		return 0, 0, false
	}
	punctAt := func(idx int, ch byte) bool {
		return idx < len(toks) && toks[idx].kind == tokPunct && toks[idx].ch == ch
	}
	signAt := func(idx int) (byte, bool) {
		if idx < len(toks) && toks[idx].kind == tokSign {
			return toks[idx].ch, true
		}
		return 0, false
	}

	// Walk the tokens, reading month, am/pm and zone words, times, slash and dash
	// dates, and signed offsets, and setting bare numbers aside.
	for i := 0; i < len(toks); {
		tok := toks[i]
		switch tok.kind {
		case tokWord:
			if m, ok := monthOf(tok.word); ok {
				if month != nil {
					return 0, false
				}
				mv := m
				month = &mv
			} else if tok.word == "am" || tok.word == "pm" {
				isPM := tok.word == "pm"
				pm = &isPM
			} else if z, ok := zoneWordOffset(tok.word); ok {
				zv := z
				offset = &zv
				if sg, ok := signAt(i + 1); ok {
					if n, l, ok := numAt(i + 2); ok {
						var mins int64
						if l <= 2 {
							mins = n * 60
						} else {
							mins = (n/100)*60 + n%100
						}
						if sg == '-' {
							mins = -mins
						}
						offset = &mins
						i += 2
					}
				}
			} else if !isWeekdayWord(tok.word) {
				return 0, false
			}
			i++

		case tokNum:
			n, l := tok.num, tok.width
			if punctAt(i+1, ':') && h == nil {
				hv := n
				h = &hv
				mVal, _, ok := numAt(i + 2)
				if !ok {
					return 0, false
				}
				mi = mVal
				i += 3
				if punctAt(i, ':') {
					sVal, _, ok := numAt(i + 1)
					if !ok {
						return 0, false
					}
					sec = sVal
					i += 2
					if punctAt(i, '.') {
						if f, fl, ok := numAt(i + 1); ok {
							ms = int64(math.Floor(float64(f) / math.Pow10(fl-3)))
							i += 2
						}
					}
				}
				continue
			}
			if punctAt(i+1, '/') {
				b2, _, ok := numAt(i + 2)
				if !ok {
					return 0, false
				}
				var hasC bool
				var cVal int64
				var cLen int
				if punctAt(i+3, '/') {
					cVal, cLen, ok = numAt(i + 4)
					if !ok {
						return 0, false
					}
					hasC = true
					i += 5
				} else {
					i += 3
				}
				if l >= 3 {
					if !hasC {
						return 0, false
					}
					yv, mv, dv := n, b2-1, cVal
					year, month, dt = &yv, &mv, &dv
				} else {
					mv, dv := n-1, b2
					month, dt = &mv, &dv
					if hasC {
						yv := expandTwoDigitYear(cVal, cLen)
						year = &yv
					}
				}
				continue
			}
			if sg, ok := signAt(i + 1); ok && sg == '-' {
				if b2, _, ok := numAt(i + 2); ok {
					if sg2, ok := signAt(i + 3); ok && sg2 == '-' {
						if c, _, ok := numAt(i + 4); ok {
							yv, mv, dv := n, b2-1, c
							year, month, dt = &yv, &mv, &dv
							i += 5
							continue
						}
					}
					return 0, false
				}
			}
			nums = append(nums, numPair{n: n, w: l})
			i++

		case tokSign:
			n, l, ok := numAt(i + 1)
			if !ok {
				return 0, false
			}
			if (h != nil && offset == nil) || (offset != nil && *offset == 0 && l == 4) {
				var mins int64
				if l <= 2 {
					mins = n * 60
				} else {
					mins = (n/100)*60 + n%100
				}
				if tok.ch == '-' {
					mins = -mins
				}
				offset = &mins
				i += 2
			} else {
				return 0, false
			}

		case tokPunct:
			i++
		}
	}

	// Take a leading bare number from 1 to 12 as the month when no month name was
	// read, then assign the other bare numbers to the day and year.
	if month == nil && len(nums) > 0 && nums[0].n >= 1 && nums[0].n <= 12 {
		mv := nums[0].n - 1
		month = &mv
		nums = nums[1:]
	}
	for _, p := range nums {
		switch {
		case month != nil && dt == nil && p.w <= 2 && p.n <= 31:
			dv := p.n
			dt = &dv
		case year == nil:
			yv := expandTwoDigitYear(p.n, p.w)
			year = &yv
		case dt == nil && p.n <= 31:
			dv := p.n
			dt = &dv
		default:
			return 0, false
		}
	}

	// Require a month, and default the year to 2001 and the day to 1.
	if month == nil {
		return 0, false
	}
	yVal := int64(2001)
	if year != nil {
		yVal = *year
	}
	dVal := int64(1)
	if dt != nil {
		dVal = *dt
	}

	// Default the hour to 0, and convert a 12-hour clock to 24 hours.
	hour := int64(0)
	if h != nil {
		hour = *h
	}
	if pm != nil {
		if hour > 12 {
			return 0, false
		}
		if hour == 12 {
			hour = 0
		}
		if *pm {
			hour += 12
		}
	}

	// Reject values out of range.
	if *month < 0 || *month > 11 || dVal < 1 || dVal > 31 || hour > 24 || mi > 59 || sec > 59 {
		return 0, false
	}

	// Build the time value, subtracting an explicit offset, and reading a time
	// with no offset as local time.
	dayn := makeDay(float64(yVal), float64(*month), float64(dVal))
	t := makeDate(dayn, makeTime(float64(hour), float64(mi), float64(sec), float64(ms)))
	if offset != nil {
		return t - float64(*offset)*msPerMinute, true
	}
	return utc(t, clock), true
}
