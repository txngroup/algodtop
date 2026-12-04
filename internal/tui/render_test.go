package tui

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"algod.top/internal/api"
	"algod.top/internal/collector"
	"algod.top/internal/health"
	"algod.top/internal/model"
)

var update = flag.Bool("update", false, "rewrite golden files")

func fixture() *Model {
	now := time.Date(2026, 11, 3, 10, 52, 14, 0, time.UTC)
	ok := health.Status{Level: health.OK}
	warn := health.Status{Level: health.Warn, Reasons: []health.Reason{{Rule: "key_expiry_warn", Level: health.Warn, Text: "participation key for ABCDEF... expires in 6 days"},
		{Rule: "version_behind", Level: health.Warn, Text: "version 4.4.0 is behind 4.4.1 on mainnet, another mainnet stable node"}}}
	down := health.Status{Level: health.Critical, Reasons: []health.Reason{{Rule: "down", Level: health.Critical, Text: "algod is down for 2h5m0s (no live algod.pid)"}}}
	mk := func(name, netw, ver string, round uint64, lag, rt float64, p collector.PeerCounts, cpu, rss, in, out float64, h health.Status, up bool) api.NodeView {
		st := collector.State{Name: name, Network: netw, Version: ver, Round: round, RoundTime: rt, Peers: p, CPU: cpu, RSS: rss,
			NetIn: in, NetOut: out, NetMethod: "nettop", Up: up, Healthy: up, HasAdmin: true, Kind: "local", TxnsPerBlk: 41, PoolSize: 312,
			RoundAt: now.Add(-time.Duration(lag * float64(time.Second))).UnixNano(), UpSince: now.Add(-50 * time.Hour).UnixNano()}
		return api.NodeView{State: st, Health: h, Summary: h.Summary(), Lag: lag}
	}
	nodes := []api.NodeView{
		mk("mainnet", "mainnet", "4.4.1", 52184330, 0.6, 2.79, collector.PeerCounts{WSIn: 12, WSOut: 4, P2PIn: 38, P2POut: 4}, 6.1, 2.1e9, 410*1024, 380*1024, ok, true),
		mk("testnet", "testnet", "4.4.1", 61022817, 0.4, 2.80, collector.PeerCounts{WSIn: 8, WSOut: 4, P2PIn: 11, P2POut: 4}, 2.3, 1.4e9, 95*1024, 90*1024, ok, true),
		mk("localnet", "localnet", "5.1.0", 9330871, 0.5, 2.01, collector.PeerCounts{WSIn: 2, WSOut: 4, P2PIn: 6, P2POut: 4}, 1.9, 1.1e9, 40*1024, 38*1024, ok, true),
		mk("mainnet-2", "mainnet", "4.4.0", 52184329, 0.8, 2.79, collector.PeerCounts{WSIn: 4, WSOut: 4}, 1.2, 0.9e9, 30*1024, 28*1024, warn, true),
		mk("betanet", "betanet", "", 0, 0, 0, collector.PeerCounts{}, 0, 0, 0, 0, down, false),
	}
	nodes[4].DownSince = now.Add(-(2*time.Hour + 5*time.Minute)).UnixNano()
	nodes[0].PeerList = []collector.PeerInfo{
		{Addr: "/ip4/203.0.113.4/tcp/4190", IP: "203.0.113.4", Network: "p2p", Direction: "in", Since: now.Add(-3 * time.Hour).UnixNano(), HasUsage: true, RateIn: 20480, RateOut: 10240, Streams: []string{"/algorand-ws/2.2.0"}},
		{Addr: "relay.example.net:4160", IP: "relay.example.net", Network: "ws", Direction: "out", Since: now.Add(-26 * time.Hour).UnixNano()},
		// Connected since the last poll, so its rate is not known yet.
		{Addr: "/ip4/198.51.100.7/tcp/4190", IP: "198.51.100.7", Network: "p2p", Direction: "out", Since: now.Add(-20 * time.Second).UnixNano(), HasUsage: true, BytesIn: 64 << 10, BytesOut: 32 << 10, RateUnknown: true},
	}
	nodes[0].PeerUsage = true
	evs := []model.Event{
		{Time: now.Add(-20 * time.Minute).UnixNano(), Node: "mainnet-2", Kind: "log-warn", Severity: model.SevWarn, Msg: "participation key for ABC... expires in 6 days"},
		{Time: now.Add(-5 * time.Minute).UnixNano(), Node: "mainnet", Kind: model.EvDisconnect, Severity: model.SevInfo, Msg: "",
			Attrs: map[string]any{"direction": "in", "network": "p2p", "ip": "1.2.3.4", "reason": "reset"}},
	}
	return &Model{W: 120, H: 20, Now: now, UTC: true, Style: Style{}, Nodes: nodes, Events: evs, Sel: 0,
		Status: api.DaemonStatus{Host: "algod-host", Started: now.Add(-76 * time.Hour).UnixNano(), StoreBytes: 2100 << 20, Platform: "darwin/arm64"},
		Spark:  map[string][]float64{"mainnet|rtime": {2.7, 2.8, 2.9, 2.7, 3.1, 2.8, 2.6, 2.7}}, At: map[string]Point{}}
}

func golden(t *testing.T, name string, lines []string) {
	t.Helper()
	got := strings.Join(lines, "\n") + "\n"
	path := filepath.Join("testdata", name+".golden")
	if *update {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/tui -update)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from golden file:\n--- got ---\n%s--- want ---\n%s", name, got, want)
	}
}

func TestMainScreen(t *testing.T) {
	m := fixture()
	golden(t, "main", Render(m))
}

// A node with several reasons lists them one per line.
func TestNodeScreenReasons(t *testing.T) {
	m := fixture()
	m.Screen, m.Node, m.H = ScreenNode, "mainnet-2", 8
	golden(t, "node-reasons", Render(m))
}

func TestNodeScreen(t *testing.T) {
	m := fixture()
	m.Screen, m.Node, m.H = ScreenNode, "mainnet", 30
	golden(t, "node", Render(m))
}

// A down node says how long it has been down, not how long its last
// process ran.
func TestNodeScreenDown(t *testing.T) {
	m := fixture()
	m.Nodes[4].StartTime = m.Now.Add(-30 * 24 * time.Hour).UnixNano()
	m.Screen, m.Node, m.H = ScreenNode, "betanet", 6
	golden(t, "node-down", Render(m))
}

// A node whose agent the hub cannot reach keeps the agent's last report.
// Its row shows the round and lag, and no peers, CPU, RSS or rates.
func TestStaleAgentNode(t *testing.T) {
	m := fixture()
	n := &m.Nodes[1]
	n.Kind, n.Remote = "agent", "edge"
	n.StaleSince = m.Now.Add(-(14*time.Hour + 36*time.Minute)).UnixNano()
	n.Health = health.Status{Level: health.Critical, Reasons: []health.Reason{{Rule: "agent_unreachable", Level: health.Critical, Text: "agent edge unreachable for 14h36m0s: no answer"}}}
	var row string
	for _, l := range Render(m) {
		if strings.HasPrefix(strings.TrimSpace(l), "testnet") {
			row = l
		}
	}
	f := strings.Fields(row)
	if len(f) < 11 || f[3] != "61022817" || f[5] != "2.80s" {
		t.Fatalf("round and round time should stay: %q", row)
	}
	for i := 6; i <= 10; i++ {
		if f[i] != "-" {
			t.Errorf("column %d is %q, want -: %q", i, f[i], row)
		}
	}
	m.Screen, m.Node, m.H = ScreenNode, "testnet", 6
	head := Render(m)[1]
	if !strings.Contains(head, "agent unreachable 14h 36m") || strings.Contains(head, " up ") {
		t.Errorf("node header: %q", head)
	}
}

func TestTimeCursor(t *testing.T) {
	m := fixture()
	m.Cursor = time.Date(2026, 11, 3, 9, 30, 0, 0, time.UTC).UnixNano()
	m.At["mainnet"] = Point{Round: 52181000, Lag: 0.5, RTime: 2.75, CPU: 5, RSS: 2e9, NetIn: 300 * 1024, NetOut: 280 * 1024, Up: 1,
		Peers: collector.PeerCounts{WSIn: 10, WSOut: 4, P2PIn: 30, P2POut: 4}}
	lines := Render(m)
	if !strings.Contains(lines[1], "at 2026-11-03 09:30:00") {
		t.Fatalf("header does not show the cursor: %q", lines[1])
	}
	golden(t, "cursor", lines)
}

func TestHelpAndEmpty(t *testing.T) {
	m := fixture()
	m.Screen = ScreenHelp
	golden(t, "help", Render(m))
	m.Screen = ScreenEmpty
	golden(t, "empty", Render(m))
}

func TestSparkASCIIAndGaps(t *testing.T) {
	s := Style{}
	got := s.Spark([]float64{0, 1, 2, 3, 4, 5, 6, 7}, 8, true)
	if got != "_.-~=+*#" {
		t.Fatalf("ascii spark %q", got)
	}
	nan := []float64{1, 2}
	nan = append(nan, nanVal(), nanVal(), 3, 4)
	if g := s.Spark(nan, 6, true); g[2] != ' ' || g[3] != ' ' {
		t.Fatalf("gap drawn as a value: %q", g)
	}
	u := Style{Unicode: true}
	if r := []rune(u.Spark([]float64{0, 10}, 2, true)); r[1] != '\u2588' {
		t.Fatalf("unicode spark %q", string(r))
	}
}

func nanVal() float64 { var z float64; return z / z }

func TestBatchJSONAndTable(t *testing.T) {
	m := fixture()
	var b strings.Builder
	src := &fakeSource{nodes: m.Nodes, st: m.Status}
	if err := Batch(&b, BatchOptions{Source: src, Width: 120}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "mainnet") || !strings.Contains(b.String(), "DOWN") {
		t.Fatalf("batch output:\n%s", b.String())
	}
	b.Reset()
	Batch(&b, BatchOptions{Source: src, JSON: true})
	if !strings.HasPrefix(b.String(), `{"time":`) {
		t.Fatalf("json output %q", b.String())
	}
}

// A node name longer than the old fixed column must not run into the
// event kind.
func TestEventLineLongNodeName(t *testing.T) {
	m := fixture()
	m.Nodes = append(m.Nodes, api.NodeView{State: collector.State{Name: "mainnet-archive"}})
	e := model.Event{Time: m.Now.UnixNano(), Node: "mainnet-archive", Kind: model.EvDisconnect,
		Attrs: map[string]any{"direction": "in", "network": "p2p", "ip": "203.0.113.7", "reason": "ReadError"}}
	if line := m.eventLine(e, true); !strings.Contains(line, "mainnet-archive  disconnect") {
		t.Fatalf("%q", line)
	}
}

// An event kind longer than the old 12-cell column must keep its name and
// a gap before the message.
func TestEventLineLongKind(t *testing.T) {
	m := fixture()
	for _, k := range []string{model.EvAlertRepeated, model.EvConfigEffective, model.EvRetention} {
		e := model.Event{Time: m.Now.UnixNano(), Node: "mainnet-1", Kind: k, Msg: "key-expiry: soon"}
		if line := m.eventLine(e, true); !strings.Contains(line, k+"  ") && !strings.Contains(line, k+" key-expiry") {
			t.Fatalf("%q", line)
		}
	}
}

// TestNodePaneScroll: on the node screen, the keys scroll the open pane
// within its rows, and the footer says which rows show.
func TestNodePaneScroll(t *testing.T) {
	m := fixture()
	m.Screen, m.Node, m.H = ScreenNode, "mainnet", 30
	var peers []collector.PeerInfo
	for i := range 50 {
		peers = append(peers, collector.PeerInfo{Addr: fmt.Sprintf("10.0.0.%02d:4160", i), IP: fmt.Sprintf("10.0.0.%02d", i), Network: "ws", Direction: "out", Since: m.Now.UnixNano()})
	}
	m.Nodes[0].PeerList = peers
	a := &App{m: *m}
	screen := func() string { return strings.Join(Render(&a.m), "\n") }
	footer := func() string {
		lines := Render(&a.m)
		return strings.TrimSpace(lines[len(lines)-1])
	}
	s := screen()
	rows := a.m.paneRows
	if !strings.Contains(s, "10.0.0.00:4160") || strings.Contains(s, "10.0.0.49:4160") || rows < 2 {
		t.Fatalf("first page, %d rows:\n%s", rows, s)
	}
	if want := fmt.Sprintf("rows 1-%d of 50", rows); !strings.HasPrefix(footer(), want) {
		t.Errorf("footer %q, want %q", footer(), want)
	}
	a.key(kDown)
	if a.m.Scroll != 1 || !strings.HasPrefix(footer(), fmt.Sprintf("rows 2-%d of 50", rows+1)) {
		t.Errorf("down: scroll %d, footer %q", a.m.Scroll, footer())
	}
	a.key(kEnd)
	if s := screen(); !strings.Contains(s, "10.0.0.49:4160") || a.m.Scroll != 50-rows {
		t.Errorf("end: scroll %d\n%s", a.m.Scroll, s)
	}
	a.key(kDown)
	if a.m.Scroll != 50-rows {
		t.Errorf("scrolled past the end: %d", a.m.Scroll)
	}
	a.key(kPgUp)
	if a.m.Scroll != 50-rows-(rows-1) {
		t.Errorf("pgup: %d", a.m.Scroll)
	}
	a.key(kHome)
	if a.m.Scroll != 0 {
		t.Errorf("home: %d", a.m.Scroll)
	}
	// The node list's selection does not move on the node screen.
	if a.m.Sel != 0 {
		t.Errorf("selection moved to %d", a.m.Sel)
	}
	a.key('e')
	if a.m.Pane != PaneEvents || a.m.Scroll != 0 {
		t.Errorf("pane change kept scroll %d", a.m.Scroll)
	}
}

func TestReadKeysPaging(t *testing.T) {
	ch := make(chan int, 16)
	go readKeys(strings.NewReader("\x1b[5~\x1b[6~\x1b[H\x1b[F\x1b[1~\x1b[4~\x1b[Aq"), ch)
	want := []int{kPgUp, kPgDn, kHome, kEnd, kHome, kEnd, kUp, 'q'}
	for i, w := range want {
		select {
		case k := <-ch:
			if k != w {
				t.Fatalf("key %d: got %d, want %d", i, k, w)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("key %d: nothing read", i)
		}
	}
}

// A stalled node has no round time: the row and the node screen show "-"
// rather than the round time from before it stopped.
func TestStalledNodeRoundTime(t *testing.T) {
	m := fixture()
	n := &m.Nodes[1]
	n.Lag = 140000
	n.Health = health.Status{Level: health.Critical, Reasons: []health.Reason{{Rule: "stalled", Level: health.Critical, Text: "last round is 38h53m20s old"}}}
	n.RoundP99 = 2.9
	n.ClearStalledRoundTime()
	var row string
	for _, l := range Render(m) {
		if strings.HasPrefix(strings.TrimSpace(l), "testnet") {
			row = l
		}
	}
	if !strings.Contains(row, " 61022817 ") || strings.Contains(row, "2.80s") {
		t.Errorf("round time column should be -: %q", row)
	}
	m.Sel = 1
	if l := Render(m)[1]; !strings.Contains(l, "rtime -") {
		t.Errorf("summary line should say rtime -: %q", l)
	}
	m.Screen, m.Node, m.H = ScreenNode, "testnet", 30
	for _, l := range Render(m) {
		for _, label := range []string{"round time", "p99 round"} {
			if f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(l), label)); strings.HasPrefix(strings.TrimSpace(l), label) && (len(f) == 0 || f[0] != "-") {
				t.Errorf("%s should be -: %q", label, l)
			}
		}
	}
}

// Batch mode's table hides a stalled node's round time. Its JSON keeps
// the value, as the API does.
func TestBatchStalledRoundTime(t *testing.T) {
	m := fixture()
	m.Nodes[1].Health = health.Status{Level: health.Critical, Reasons: []health.Reason{{Rule: "stalled", Level: health.Critical, Text: "last round is 38h53m20s old"}}}
	var b strings.Builder
	Batch(&b, BatchOptions{Source: &fakeSource{nodes: append([]api.NodeView(nil), m.Nodes...), st: m.Status}, JSON: true})
	if !strings.Contains(b.String(), `"round_time":2.8`) {
		t.Errorf("json should keep the round time: %s", b.String())
	}
	b.Reset()
	if err := Batch(&b, BatchOptions{Source: &fakeSource{nodes: m.Nodes, st: m.Status}, Width: 120}); err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(b.String(), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "testnet") && strings.Contains(l, "2.80s") {
			t.Errorf("stalled row shows a round time: %q", l)
		}
	}
}
