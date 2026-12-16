package conformance

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// dayMS is one day in milliseconds.
const dayMS = 86_400_000.0

// zonesFromMS is 2000-01-01T00:00:00Z, the first day a fixture clock's zones
// cover.
const zonesFromMS = 946_684_800_000.0

// errClockUnavailable is the error a fixture clock with now=error gives.
var errClockUnavailable = errors.New("clock unavailable")

// fixtureZone is one local zone of a fixture clock.
type fixtureZone struct {
	name     string
	offsetMS float64
}

// fixtureClock is the clock a case asks for on its first line,
// `// clock: now=<ms|error> zones=<name>:<minutes>,...`. now is the time Date
// reads, or an error for now=error. Zone i is the local zone's designation and
// offset in minutes east of UTC on UTC day i from 2000-01-01; any other
// instant has the first zone. The reference runner reads the same line
// (psychoscript/src/main.rs).
type fixtureClock struct {
	now   float64
	noNow bool
	zones []fixtureZone
}

// parseFixtureClock reads the clock line of source, or gives nil when the case
// has none or it is malformed.
func parseFixtureClock(source string) *fixtureClock {
	// The clock line is the first line.
	first, _, _ := strings.Cut(source, "\n")
	rest, ok := strings.CutPrefix(first, "// clock:")
	if !ok {
		return nil
	}

	// Read each key=value field; any other field rejects the line.
	c := &fixtureClock{noNow: true}
	for _, field := range strings.Fields(rest) {
		key, value, ok := strings.Cut(field, "=")
		if !ok {
			return nil
		}
		switch {
		case key == "now" && value == "error":
			c.noNow = true
		case key == "now":
			n, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return nil
			}
			c.now, c.noNow = n, false
		case key == "zones":
			for zone := range strings.SplitSeq(value, ",") {
				i := strings.LastIndexByte(zone, ':')
				if i < 0 {
					return nil
				}
				minutes, err := strconv.ParseFloat(zone[i+1:], 64)
				if err != nil {
					return nil
				}
				c.zones = append(c.zones, fixtureZone{zone[:i], minutes * 60_000})
			}
		default:
			return nil
		}
	}
	if len(c.zones) == 0 {
		return nil
	}
	return c
}

// NowMS is the fixed time, or errClockUnavailable.
func (c *fixtureClock) NowMS() (float64, error) {
	if c.noNow {
		return 0, errClockUnavailable
	}
	return c.now, nil
}

// UTCOffsetMS is the zone of utcMS's day.
func (c *fixtureClock) UTCOffsetMS(utcMS float64) (float64, string) {
	day := math.Floor((utcMS - zonesFromMS) / dayMS)
	i := 0
	if day >= 0 && day < float64(len(c.zones)) {
		i = int(day)
	}
	return c.zones[i].offsetMS, c.zones[i].name
}
