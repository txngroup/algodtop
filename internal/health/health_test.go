package health

import (
	"strings"
	"testing"
	"time"

	"algod.top/internal/collector"
)

func base() collector.State {
	now := time.Now()
	return collector.State{Name: "n", Kind: "local", Up: true, Healthy: true, Ready: true, Round: 100, RoundAt: now.UnixNano(),
		DiskFree: 500, DiskTotal: 1000, HasAdmin: true, Peers: collector.PeerCounts{P2POut: 4, P2PIn: 10}, Version: "4.4.1", Network: "mainnet"}
}

func TestOK(t *testing.T) {
	s := base()
	st := Evaluate(&s, Context{})
	if st.Level != OK || st.Summary() != "OK" {
		t.Fatalf("%+v", st)
	}
}

// A key whose account was closed can never vote, so its expiry is not a
// problem.
func TestClosedAccountKeyDoesNotExpire(t *testing.T) {
	s := base()
	s.Keys = []collector.PartKeyState{{Address: "ABCDEFGHIJ", RoundsLeft: 10, DaysLeft: 1, Closed: true}}
	if st := Evaluate(&s, Context{}); st.Level != OK {
		t.Fatalf("%+v", st.Reasons)
	}
}

func TestRules(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name  string
		mod   func(*collector.State)
		rule  string
		level Level
		text  string
	}{
		{"down", func(s *collector.State) { s.Up = false; s.LastError = "connection refused" }, "down", Critical, "algod is down (connection refused)"},
		{"downfor", func(s *collector.State) {
			s.Up, s.LastError, s.DownSince = false, "connection refused", now.Add(-(7*time.Hour + 20*time.Minute)).UnixNano()
		}, "down", Critical, "algod is down for 7h20m0s (connection refused)"},
		{"stalled", func(s *collector.State) { s.RoundAt = now.Add(-45 * time.Second).UnixNano() }, "stalled", Critical, "last round is"},
		{"catchup", func(s *collector.State) { s.RoundAt = now.Add(-45 * time.Second).UnixNano(); s.Catchup = true }, "catchup", Warn, "catchup"},
		{"token", func(s *collector.State) {
			s.Round, s.RoundAt = 0, 0
			s.StatusErr, s.StatusErrAt = "algod rejects the API token (HTTP 401)", now.Add(-45*time.Second).UnixNano()
		}, "stalled", Critical, "cannot read the round for 45s: algod rejects the API token (HTTP 401)"},
		{"tokenlater", func(s *collector.State) {
			s.RoundAt = now.Add(-2 * time.Minute).UnixNano()
			s.StatusErr, s.StatusErrAt = "algod rejects the API token (HTTP 401)", now.Add(-time.Minute).UnixNano()
		}, "stalled", Critical, "cannot read the round for 2m0s"},
		{"disk", func(s *collector.State) { s.DiskFree = 20 }, "disk", Critical, "2.0% free"},
		{"key6", func(s *collector.State) {
			s.Keys = []collector.PartKeyState{{Address: "ABCDEFGHIJ", RoundsLeft: 1000, DaysLeft: 6}}
		}, "key_expiry_warn", Warn, "participation key for ABCDEF... expires in 6 days"},
		{"key1", func(s *collector.State) {
			s.Keys = []collector.PartKeyState{{Address: "ABCDEFGHIJ", RoundsLeft: 10, DaysLeft: 1}}
		}, "key_expiry", Critical, "expires in 1 day"},
		{"suspended", func(s *collector.State) {
			s.Accounts = []collector.AccountState{{Address: "XYZXYZXYZ", Status: "Suspended"}}
		}, "account_offline", Critical, "suspended"},
		{"nooutgoing", func(s *collector.State) { s.Peers = collector.PeerCounts{P2PIn: 3} }, "no_outgoing", Warn, "0 outgoing"},
		{"clock", func(s *collector.State) { s.ClockKnown, s.ClockOff = true, 1.7 }, "clock", Critical, "+1.70s"},
		// algod says why the round stopped, so the reason says so at once.
		{"unsupported", func(s *collector.State) { s.Unsupported = true }, "stalled", Critical,
			"stopped at round 100: the network upgraded to a protocol this algod does not support; upgrade algod"},
		{"upgradesoon", func(s *collector.State) { s.UpgradeRound, s.RoundTime = 1000, 2.8 }, "upgrade_unsupported", Warn,
			"upgrades its protocol at round 1000, in about 42m0s, and this algod does not support it"},
		{"upgradelater", func(s *collector.State) { s.UpgradeRound, s.RoundTime = 200100, 2.8 }, "upgrade_unsupported", Warn,
			"in about 6 days"},
	}
	for _, c := range cases {
		s := base()
		c.mod(&s)
		st := Evaluate(&s, Context{Now: now})
		found := false
		for _, r := range st.Reasons {
			if r.Rule == c.rule && r.Level == c.level && strings.Contains(r.Text, c.text) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: reasons %+v", c.name, st.Reasons)
		}
	}
}

// algod.top's own problems reach every node's health. finish used to take
// the Status by value while add wrote to Evaluate's copy, so all of these
// were lost and a paused store showed as OK.
func TestDaemonProblems(t *testing.T) {
	cases := []struct {
		name  string
		d     Daemon
		mod   func(*collector.State)
		level Level
		text  string
	}{
		{"paused", Daemon{Paused: true}, nil, Critical, "paused writes at the disk floor"},
		{"dropped", Daemon{DroppedSeries: map[string]map[string]int64{"n": {"m_d": 1, "m_c": 1, "m_b": 1, "m_a": 1}}}, nil, Warn,
			"dropped series over the cap: m_a, m_b, m_c, ..."},
		{"floor", Daemon{FloorDeleted: map[string]string{"n": "raw history is 12 days instead of 30"}}, nil, Warn, "raw history is 12 days"},
		{"shared", Daemon{SharedVolume: map[string]float64{"n": 0.1}}, nil, Warn, "shares a volume with this node at 10% free"},
		{"projected", Daemon{ProjectedOver: true}, nil, Warn, "projected algod.top disk use"},
		{"missed", Daemon{}, func(s *collector.State) { s.MissedScrapes, s.Reachable = 3, false }, Warn, "missed scrapes"},
		{"down", Daemon{Paused: true}, func(s *collector.State) { s.Up = false }, Critical, "paused writes"},
	}
	for _, c := range cases {
		s := base()
		s.Reachable = true
		if c.mod != nil {
			c.mod(&s)
		}
		st := Evaluate(&s, Context{Daemon: c.d})
		found := false
		for _, r := range st.Reasons {
			if r.Rule == "algodtop" && r.Level == c.level && strings.Contains(r.Text, c.text) {
				found = true
			}
		}
		if !found || st.Level < c.level {
			t.Errorf("%s: level %v, reasons %+v", c.name, st.Level, st.Reasons)
		}
	}
	s := base()
	s.Unavailable = []string{"disk_io"}
	if st := Evaluate(&s, Context{}); len(st.Disabled) != 1 || st.Disabled[0].Rule != "disk_io" {
		t.Errorf("disabled %+v", st.Disabled)
	}
}

// A node whose /v2/status fails has no round. It used to read as a lag of
// 0 and stay OK. It is now Warn at once and stalled after 30 s, since its
// lag runs from the first failure.
func TestStatusErrorCountsAsLag(t *testing.T) {
	now := time.Now()
	s := base()
	s.Round, s.RoundAt = 0, 0
	s.StatusErr, s.StatusErrAt = "no API token is set (HTTP 401)", now.Add(-10*time.Second).UnixNano()
	st := Evaluate(&s, Context{Now: now})
	if want := "Warn: cannot read the round: no API token is set (HTTP 401)"; st.Summary() != want {
		t.Fatalf("10 s after the first failure: %q, want %q", st.Summary(), want)
	}
	st = Evaluate(&s, Context{Now: now.Add(25 * time.Second)})
	if want := "Critical: cannot read the round for 35s: no API token is set (HTTP 401)"; st.Summary() != want {
		t.Fatalf("35 s after the first failure: %q, want %q", st.Summary(), want)
	}
	// A node that had rounds rides out a short failure, such as a timeout.
	s = base()
	s.RoundAt = now.Add(-3 * time.Second).UnixNano()
	s.StatusErr, s.StatusErrAt = "context deadline exceeded", now.UnixNano()
	if st := Evaluate(&s, Context{Now: now}); st.Level != OK {
		t.Fatalf("a timeout after a round 3 s ago: %s", st.Summary())
	}
}

func TestVersionBehind(t *testing.T) {
	rel := func(name, ver, branch, channel string) collector.State {
		s := base()
		s.Name, s.Version, s.Branch, s.Channel = name, ver, branch, channel
		return s
	}
	s := rel("n", "4.4.1", "rel/stable", "stable")
	other := rel("m2", "4.5.0", "rel/stable", "stable")
	st := Evaluate(&s, Context{Fleet: []collector.State{s, other}})
	if st.Level != Warn || !strings.Contains(st.Summary(), "behind 4.5.0 on m2") {
		t.Fatal(st.Summary())
	}
	// None of these is a newer release of the same channel.
	for _, o := range []collector.State{
		rel("dev", "4.5.310000", "feature/y", "dev"),
		rel("devrel", "4.4.310000", "rel/stable", "dev"),
		rel("bigbuild", "4.4.310000", "rel/stable", "stable"),
		rel("beta", "4.5.0", "rel/beta", "beta"),
		rel("nochannel", "4.5.0", "", ""),
	} {
		st := Evaluate(&s, Context{Fleet: []collector.State{s, o}})
		if st.Level != OK {
			t.Errorf("%s (%s %s): %s", o.Name, o.Version, o.Branch, st.Summary())
		}
	}
	// A developer build is never behind a release.
	d := rel("dev", "4.4.310000", "feature/x", "dev")
	if st := Evaluate(&d, Context{Fleet: []collector.State{d, other}}); st.Level != OK {
		t.Error(st.Summary())
	}
	if CompareVersions("5.1.310000", "4.8.300000") != 1 {
		t.Fatal("compare")
	}
}

// An account renewed with a new key keeps the old one installed. The old
// key's expiry is not a problem once the new key votes.
func TestRenewedKeyIsNotExpiring(t *testing.T) {
	s := base()
	s.Keys = []collector.PartKeyState{
		{Address: "ABCDEFGHIJ", First: 1, Last: 110, RoundsLeft: 10, DaysLeft: 0.7, Superseded: true},
		{Address: "ABCDEFGHIJ", First: 90, Last: 10000, RoundsLeft: 9900, DaysLeft: 300, Active: true},
	}
	if st := Evaluate(&s, Context{}); st.Level != OK {
		t.Fatal(st.Summary())
	}
	// Until the new key votes, the old one is in charge and the message
	// says that a later key exists.
	s.Keys[0].Superseded, s.Keys[0].Active, s.Keys[1].Active = false, true, false
	st := Evaluate(&s, Context{})
	if st.Level != Critical || !strings.Contains(st.Summary(), "a later key is installed but has not voted") {
		t.Fatal(st.Summary())
	}
}

// algod retries block catchup every few rounds while it cannot reach the
// network. Those attempts must not hide a stall. Only fast catchup, which
// holds the round while it restores the ledger, excuses an old round.
func TestCatchupDoesNotHideAStall(t *testing.T) {
	now := time.Now()
	has := func(st Status, rule string, l Level, text string) bool {
		for _, r := range st.Reasons {
			if r.Rule == rule && r.Level == l && strings.Contains(r.Text, text) {
				return true
			}
		}
		return false
	}

	s := base()
	s.RoundAt, s.Catchup = now.Add(-45*time.Second).UnixNano(), true
	st := Evaluate(&s, Context{Now: now})
	if st.Level != Critical || !has(st, "stalled", Critical, "last round is 45s old, and catchup is not moving it") || !has(st, "catchup", Warn, "catchup is running") {
		t.Errorf("block catchup with an old round: %+v", st)
	}

	s.RoundAt = now.Add(-2 * time.Second).UnixNano()
	if st := Evaluate(&s, Context{Now: now}); st.Level != Warn || has(st, "stalled", Critical, "") {
		t.Errorf("block catchup that moves the round: %+v", st)
	}

	s.RoundAt, s.Catchpoint = now.Add(-10*time.Minute).UnixNano(), "52180000#ABCDEF"
	st = Evaluate(&s, Context{Now: now})
	if st.Level != Warn || !has(st, "catchup", Warn, "fast catchup to catchpoint 52180000#ABCDEF is running") {
		t.Errorf("fast catchup: %+v", st)
	}
}

// A stopped node has one reason, the stop. The pending upgrade it did not
// support is now the past.
func TestUnsupportedStopIsTheOnlyReason(t *testing.T) {
	s := base()
	s.Unsupported, s.UpgradeRound = true, 101
	st := Evaluate(&s, Context{})
	if st.Level != Critical || len(st.Reasons) != 1 || st.Reasons[0].Rule != "stalled" {
		t.Errorf("%+v", st.Reasons)
	}
}
