package api

import (
	"testing"

	"algod.top/internal/collector"
	"algod.top/internal/health"
)

// A stalled node's round time is the mean of gaps from before it stopped,
// so the view drops it. Other reasons leave it alone.
func TestClearStalledRoundTime(t *testing.T) {
	mk := func(rules ...string) NodeView {
		v := NodeView{State: collector.State{RoundTime: 2.75, RoundP99: 2.79}}
		for _, r := range rules {
			v.Health.Reasons = append(v.Health.Reasons, health.Reason{Rule: r, Level: health.Critical})
		}
		return v
	}
	for _, tc := range []struct {
		rules []string
		want  float64
	}{
		{nil, 2.75},
		{[]string{"key_expiry"}, 2.75},
		{[]string{"stalled"}, 0},
		{[]string{"health", "stalled"}, 0},
	} {
		v := mk(tc.rules...)
		v.ClearStalledRoundTime()
		if v.RoundTime != tc.want || (tc.want == 0) != (v.RoundP99 == 0) {
			t.Errorf("reasons %v: round time %v, p99 %v; want %v", tc.rules, v.RoundTime, v.RoundP99, tc.want)
		}
	}
}
