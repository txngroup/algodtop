package collector

import (
	"fmt"
	"testing"
	"time"
)

// errorLines feeds n error lines in the minute that starts at at.
func errorLines(tl *tailer, at time.Time, n int) {
	for i := 0; i < n; i++ {
		ts := at.Add(time.Duration(i) * time.Millisecond).UTC().Format(time.RFC3339Nano)
		tl.line([]byte(fmt.Sprintf(`{"file":"ledger.go","level":"error","msg":"something failed","time":%q}`, ts)))
	}
}

// One error line must not leave a rate above zero for a day and a half:
// an alert on error_rate > 0 has to clear once the errors stop.
func TestErrorRateSettlesToZero(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	n := &Node{o: Options{Name: "n", Sink: &recSink{}, Now: func() time.Time { return now }}}
	tl := newTailer(n, nil)
	tl.flushCounts(now, false) // opens the first minute
	errorLines(tl, now, 1)
	now = now.Add(time.Minute)
	tl.flushCounts(now, false)
	if r := n.State().ErrorRate; r < 0.29 || r > 0.31 {
		t.Fatalf("rate after one error line = %v, want 0.3", r)
	}
	for i := 0; i < 15; i++ {
		now = now.Add(time.Minute)
		tl.flushCounts(now, false)
	}
	if r := n.State().ErrorRate; r != 0 {
		t.Fatalf("rate 15 quiet minutes later = %v, want 0", r)
	}
}

// Minutes with no flush, as in a backfilled log with a quiet hour, count
// as quiet minutes rather than as one.
func TestErrorRateDecaysOverAGap(t *testing.T) {
	start := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	n := &Node{o: Options{Name: "n", Sink: &recSink{}, Now: func() time.Time { return start }}}
	tl := newTailer(n, nil)
	tl.flushCounts(start, false)
	errorLines(tl, start, 100)
	// The next line comes an hour later.
	tl.line([]byte(`{"file":"node.go","level":"info","msg":"back","time":"` + start.Add(time.Hour).Format(time.RFC3339Nano) + `"}`))
	st := n.State()
	if st.ErrorRate != 0 {
		t.Fatalf("rate an hour after a burst = %v, want 0", st.ErrorRate)
	}
	// The burst seeded the baseline, which kept 0.995^59 of it.
	if st.ErrorBaseline < 74 || st.ErrorBaseline > 75 {
		t.Fatalf("baseline = %v, want about 74.4", st.ErrorBaseline)
	}

	// Without a gap the next minute keeps 0.7 of the rate.
	if r, _ := foldErrors(30, 100, 0, 0); r != 21 {
		t.Fatalf("one quiet minute: rate %v, want 21", r)
	}
	if r, _ := foldErrors(30, 100, 0, 2); r < 10.28 || r > 10.30 {
		t.Fatalf("three quiet minutes: rate %v, want 10.29", r)
	}
}
