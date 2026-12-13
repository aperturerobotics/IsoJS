package datelocale

import (
	"encoding/binary"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// errTimeZone reports a timeZone value that names no time zone.
var errTimeZone = errors.New("invalid time zone")

// parseTimeZone resolves a timeZone option as psychoscript's
// tz::TimeZone::from_posix_tz (tz-rs 0.7) does: "localtime" is the host's
// /etc/localtime; ":name", an absolute path or a zoneinfo name is a TZif
// file, which must parse once found; anything else is a POSIX TZ string
// without the RFC 8536 extensions. Zoneinfo names go through Go's loader,
// which searches the same system directories and then any embedded tzdata.
func parseTimeZone(name string) (*time.Location, error) {
	switch {
	case name == "":
		return nil, errTimeZone
	case name == "localtime":
		return loadTZFile("/etc/localtime")
	case strings.HasPrefix(name, ":"):
		return loadTZName(name[1:])
	}
	if loc, err := loadTZName(name); err == nil || !errors.Is(err, os.ErrNotExist) {
		return loc, err
	}
	return parsePosixTZ(strings.Trim(name, " \t\n\v\f\r"))
}

// loadTZName loads a TZif file by absolute path or zoneinfo name. A file
// that is missing reports os.ErrNotExist; one that does not parse reports
// errTimeZone. Go's "Local" is not a zoneinfo name.
func loadTZName(name string) (*time.Location, error) {
	// Paths are files; Go's own names are not zoneinfo names.
	if strings.HasPrefix(name, "/") {
		return loadTZFile(name)
	}
	if name == "" || name == "Local" {
		return nil, os.ErrNotExist
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, os.ErrNotExist
	}
	return loc, nil
}

// loadTZFile reads and parses the TZif file at path.
func loadTZFile(path string) (*time.Location, error) {
	// A missing file falls through; a bad one is an error.
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, os.ErrNotExist
	}
	loc, err := time.LoadLocationFromTZData(path, b)
	if err != nil {
		return nil, errTimeZone
	}
	return loc, nil
}

// posixCursor reads a POSIX TZ string, as tz-rs's parse cursor does.
type posixCursor struct {
	s   string
	bad bool
}

// while reads the longest prefix whose bytes satisfy f.
func (c *posixCursor) while(f func(byte) bool) string {
	// Find the end of the run, then consume it.
	i := 0
	for i < len(c.s) && f(c.s[i]) {
		i++
	}
	v := c.s[:i]
	c.s = c.s[i:]
	return v
}

// tag reads t, marking the cursor bad when the input does not start with
// it.
func (c *posixCursor) tag(t string) {
	if !strings.HasPrefix(c.s, t) {
		c.bad = true
		return
	}
	c.s = c.s[len(t):]
}

// optional reads t when the input starts with it.
func (c *posixCursor) optional(t string) bool {
	ok := strings.HasPrefix(c.s, t)
	if ok {
		c.s = c.s[len(t):]
	}
	return ok
}

// int reads a decimal number of at most limit, marking the cursor bad for
// none or an overflow.
func (c *posixCursor) int(limit int) int {
	n, err := strconv.Atoi(c.while(isDigitByte))
	if err != nil || n > limit {
		c.bad = true
	}
	return n
}

// designation reads a time zone designation: "<...>" or letters, of 1 to 7
// letters, digits, '+' or '-'.
func (c *posixCursor) designation() {
	var v string
	if c.optional("<") {
		i := strings.IndexByte(c.s, '>')
		if i < 0 {
			c.bad = true
			return
		}
		v, c.s = c.s[:i], c.s[i+1:]
	} else {
		v = c.while(func(b byte) bool { return b|0x20 >= 'a' && b|0x20 <= 'z' })
	}
	if len(v) < 1 || len(v) > 7 {
		c.bad = true
	}
	for i := 0; i < len(v); i++ {
		if b := v[i]; !isDigitByte(b) && !(b|0x20 >= 'a' && b|0x20 <= 'z') && b != '+' && b != '-' {
			c.bad = true
		}
	}
}

// hhmmss reads hours of at most 24 and optional minutes and seconds of at
// most 59, as seconds.
func (c *posixCursor) hhmmss() int {
	// Read the fields as tz-rs does, bounding each to an i32.
	const i32 = 1<<31 - 1
	h, m, s := c.int(i32), 0, 0
	if c.optional(":") {
		m = c.int(i32)
		if c.optional(":") {
			s = c.int(i32)
		}
	}
	if h > 24 || m > 59 || s > 59 {
		c.bad = true
	}
	return h*3600 + m*60 + s
}

// offset reads a signed offset, positive west of Greenwich.
func (c *posixCursor) offset() int {
	sign := 1
	if c.optional("-") {
		sign = -1
	} else {
		c.optional("+")
	}
	return sign * c.hhmmss()
}

// rule reads a transition day and optional time, returning them in the
// canonical form Go's tzset reads.
func (c *posixCursor) rule() string {
	// Read the day as a Julian day, a month rule or a zero-based day.
	var day string
	switch {
	case c.optional("J"):
		n := c.int(1<<16 - 1)
		if n < 1 || n > 365 {
			c.bad = true
		}
		day = "J" + strconv.Itoa(n)
	case c.optional("M"):
		m := c.int(255)
		c.tag(".")
		w := c.int(255)
		c.tag(".")
		d := c.int(255)
		if m < 1 || m > 12 || w < 1 || w > 5 || d > 6 {
			c.bad = true
		}
		day = "M" + strconv.Itoa(m) + "." + strconv.Itoa(w) + "." + strconv.Itoa(d)
	default:
		n := c.int(1<<16 - 1)
		if n > 365 {
			c.bad = true
		}
		day = strconv.Itoa(n)
	}
	t := 2 * 3600
	if c.optional("/") {
		t = c.hhmmss()
	}
	return day + "/" + posixSeconds(t)
}

// posixSeconds writes signed seconds as [-]h:mm:ss.
func posixSeconds(n int) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	return sign + strconv.Itoa(n/3600) + ":" + strconv.Itoa(n/60%60) + ":" + strconv.Itoa(n%60)
}

// parsePosixTZ parses a POSIX TZ string as tz-rs's parse_posix_tz does
// without extensions. A fixed zone becomes a fixed location; a zone with
// daylight saving rules becomes a location whose TZif footer carries the
// rules in canonical form, so Go's tzset evaluates them. tz-rs's check that
// the two rules are consistent is not ported.
func parsePosixTZ(s string) (*time.Location, error) {
	// Read the standard time; alone it is a fixed zone.
	c := &posixCursor{s: s}
	c.designation()
	std := c.offset()
	if c.bad {
		return nil, errTimeZone
	}
	if c.s == "" {
		return time.FixedZone(s, -std), nil
	}

	// Read the daylight saving time, an hour ahead unless given.
	c.designation()
	dst := std - 3600
	if !strings.HasPrefix(c.s, ",") {
		if c.s == "" {
			return nil, errTimeZone
		}
		dst = c.offset()
	}

	// Read the start and end rules, which must end the input.
	c.tag(",")
	start := c.rule()
	c.tag(",")
	end := c.rule()
	if c.bad || c.s != "" {
		return nil, errTimeZone
	}

	// Let Go's tzset evaluate the canonical rule.
	rule := "STD" + posixSeconds(std) + "DST" + posixSeconds(dst) + "," + start + "," + end
	loc, err := time.LoadLocationFromTZData(s, tzifWithRule(-std, rule))
	if err != nil {
		return nil, errTimeZone
	}
	return loc, nil
}

// tzifWithRule builds a version 2 TZif file with one local time type of
// utoff seconds, a single transition at the start of time, and rule as its
// footer, so the rule governs every instant.
func tzifWithRule(utoff int, rule string) []byte {
	// The header and the one local time type, written for both versions.
	header := func(b []byte, timecnt uint32) []byte {
		b = append(b, "TZif2"...)
		b = append(b, make([]byte, 15)...)
		// isutcnt, isstdcnt, leapcnt, timecnt, typecnt, charcnt.
		for _, n := range []uint32{0, 0, 0, timecnt, 1, 1} {
			b = binary.BigEndian.AppendUint32(b, n)
		}
		return b
	}
	ttinfo := func(b []byte) []byte {
		b = binary.BigEndian.AppendUint32(b, uint32(int32(utoff)))
		return append(b, 0, 0, 0)
	}

	// The v1 block is empty; the v2 block holds the transition and footer.
	b := ttinfo(header(nil, 0))
	b = header(b, 1)
	b = binary.BigEndian.AppendUint64(b, uint64(1)<<63)
	b = append(b, 0)
	b = ttinfo(b)
	return append(append(append(b, '\n'), rule...), '\n')
}

// isDigitByte reports whether b is an ASCII digit.
func isDigitByte(b byte) bool { return b >= '0' && b <= '9' }
