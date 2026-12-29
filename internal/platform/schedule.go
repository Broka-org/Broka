package platform

import (
	"fmt"
	"strings"
	"time"
)

// ScheduleInput is the local wall time, without browser-specific localization.
func (s Display) ScheduleInput(t time.Time) string {
	zone, err := location(s.Zone)
	if err != nil {
		return ""
	}
	t = t.In(zone)
	if s.Calendar == "persian" {
		y, m, d := Persian(t)
		return fmt.Sprintf("%04d/%02d/%02d %02d:%02d", y, m, d, t.Hour(), t.Minute())
	}
	return t.Format("2006-01-02T15:04")
}

// ParseSchedule accepts Latin, Arabic and Persian digits. Validate by round trip
// to reject normalized dates, invalid leap days and skipped DST wall times.
func (s Display) ParseSchedule(value string) (time.Time, bool) {
	zone, err := location(s.Zone)
	if err != nil {
		return time.Time{}, false
	}
	v := strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + r - '۰'
		case r >= '٠' && r <= '٩':
			return '0' + r - '٠'
		}
		return r
	}, strings.TrimSpace(value))
	if len(v) != 16 {
		return time.Time{}, false
	}
	var t time.Time
	if s.Calendar == "persian" {
		var y, m, d, h, min int
		n, e := fmt.Sscanf(v, "%04d/%02d/%02d %02d:%02d", &y, &m, &d, &h, &min)
		if n != 5 || e != nil || y < 1 || y >= 3178 || m < 1 || m > 12 || d < 1 || d > 31 {
			return time.Time{}, false
		}
		days := (m-1)*31 + d - 1
		if m > 6 {
			days = 186 + (m-7)*30 + d - 1
		}
		t = time.Date(y+621, time.March, march(y)+days, h, min, 0, 0, zone)
	} else {
		t, err = time.ParseInLocation("2006-01-02T15:04", v, zone)
		if err != nil {
			return time.Time{}, false
		}
	}
	if s.ScheduleInput(t) != v {
		return time.Time{}, false
	}
	// Reject both occurrences of a repeated local time. An editor can select
	// UTC in display settings to explicitly choose either instant.
	start, end := t.ZoneBounds()
	_, offset := t.Zone()
	for _, adjacent := range []time.Time{start.Add(-time.Second), end} {
		_, alt := adjacent.In(zone).Zone()
		if alt != offset && s.ScheduleInput(t.Add(time.Duration(offset-alt)*time.Second)) == v {
			return time.Time{}, false
		}
	}
	return t.UTC(), true
}
