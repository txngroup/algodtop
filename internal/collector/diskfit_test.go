package collector

import (
	"testing"
	"time"
)

// The disk fill forecast fits 7 days of the once-a-minute readings, not
// only the newest ones. Here a disk grew 10 GB a day for 5 days and has
// held still for the last 2: a fit of the last day alone sees no growth.
func TestDiskForecastSpansSevenDays(t *testing.T) {
	const gb = 1e9
	h := &Host{diskHist: map[string][]diskPoint{}}
	start := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	var days float64
	for i := 0; i <= 7*24*60; i++ {
		now := start.Add(time.Duration(i) * time.Minute)
		grown := min(float64(i), 5*24*60) / (24 * 60) * 10 * gb
		days = h.daysUntilFull("/data", now, 400*gb+grown, 1000*gb)
	}
	if n := len(h.diskHist["/data"]); n < 2000 || n > 7*24*60*60/diskStep+1 {
		t.Errorf("kept %d readings, want one per %d s over 7 days", n, diskStep)
	}
	// Used space ends at 450 GB; the 7-day fit's slope is below the 10 GB
	// a day of the growing days, so the disk fills in more than 55 days.
	if days < 55 || days > 200 {
		t.Errorf("days until full: got %.1f, want a 7-day fit", days)
	}
}
