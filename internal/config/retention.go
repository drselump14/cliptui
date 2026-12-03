package config

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// How long unpinned clips are kept, per kind, like Alfred's "Keep Plain
// Text: 3 Months / Keep Images: 7 Days". Pinned clips are always kept.
const (
	DefaultKeepText   = "3 months"
	DefaultKeepImages = "7 days"
)

// Keep is one kind's retention.
type Keep struct {
	Record bool          // false: don't record this kind at all ("off")
	For    time.Duration // 0: forever
}

// Expires reports whether clips of this kind are ever deleted for age.
func (k Keep) Expires() bool { return k.Record && k.For > 0 }

// Keeps reports whether a clip last copied at t is still within k.
func (k Keep) Keeps(t, now time.Time) bool {
	return k.Record && (k.For == 0 || now.Sub(t) < k.For)
}

func (k Keep) String() string {
	switch {
	case !k.Record:
		return "off"
	case k.For == 0:
		return "forever"
	default:
		return k.For.String()
	}
}

// Retention is every kind's Keep, plus an optional cap on the number of
// unpinned clips (history_keep; 0 = no cap).
type Retention struct {
	Text, Images Keep
	Max          int
}

var reKeep = regexp.MustCompile(`^(\d+)\s*([a-z]+)$`)

// ParseKeep reads a retention like "3 months", "7 days", "24h", "2w",
// "1y"; "forever" (or empty) keeps clips forever; "off" doesn't record
// the kind. "m" alone is rejected: minutes or months is anyone's guess.
func ParseKeep(s string) (Keep, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	switch v {
	case "", "forever", "always", "unlimited":
		return Keep{Record: true}, nil
	case "off", "never", "no", "none", "false", "0":
		return Keep{}, nil
	}
	m := reKeep.FindStringSubmatch(v)
	if m == nil {
		return Keep{}, fmt.Errorf("%q: want e.g. \"24 hours\", \"7 days\", \"3 months\", \"forever\" or \"off\"", s)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return Keep{}, fmt.Errorf("%q: the number must be positive", s)
	}
	var unit time.Duration
	switch m[2] {
	case "h", "hr", "hrs", "hour", "hours":
		unit = time.Hour
	case "d", "day", "days":
		unit = 24 * time.Hour
	case "w", "wk", "wks", "week", "weeks":
		unit = 7 * 24 * time.Hour
	case "mo", "mon", "month", "months":
		unit = 30 * 24 * time.Hour
	case "y", "yr", "yrs", "year", "years":
		unit = 365 * 24 * time.Hour
	default:
		return Keep{}, fmt.Errorf("%q: unknown unit %q (hours, days, weeks, months, years)", s, m[2])
	}
	return Keep{Record: true, For: time.Duration(n) * unit}, nil
}

// Retention parses keep_text / keep_images (defaults for unset ones).
func (c Config) Retention() (Retention, error) {
	text, err := ParseKeep(orDefault(c.KeepText, DefaultKeepText))
	if err != nil {
		return Retention{}, fmt.Errorf("keep_text: %w", err)
	}
	images, err := ParseKeep(orDefault(c.KeepImages, DefaultKeepImages))
	if err != nil {
		return Retention{}, fmt.Errorf("keep_images: %w", err)
	}
	return Retention{Text: text, Images: images, Max: max(0, c.HistoryKeep)}, nil
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
