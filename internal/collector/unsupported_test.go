package collector

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"algod.top/internal/fakealgod"
	"algod.top/internal/logparse"
)

// A node that reaches a protocol upgrade it does not support stops for
// good. The state says so, and algod.top stops calling /ready, for which
// algod logs an error and a goroutine dump every time.
func TestUnsupportedProtocolStop(t *testing.T) {
	dir := t.TempDir()
	fake, err := fakealgod.Start(fakealgod.Options{DataDir: dir, RoundEvery: 50 * time.Millisecond, DisableAuth: true, Peers: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer fake.Close()
	sink := &recSink{}
	n := NewNode(Options{Name: "old", Source: &LocalSource{Dir: dir}, Sink: sink, Scrape: 100 * time.Millisecond,
		PeersEvery: time.Second, StateDir: t.TempDir()})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { n.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	waitFor(t, "first round", 5*time.Second, func() bool { return n.State().Round != 0 })
	at := fake.Round() + 1000
	fake.UnsupportedUpgrade(at)
	waitFor(t, "pending upgrade", 5*time.Second, func() bool { return n.State().UpgradeRound == at })
	if st := n.State(); st.Unsupported || !st.Ready {
		t.Fatalf("before the upgrade: %+v", st)
	}

	at = fake.Round() + 3
	fake.UnsupportedUpgrade(at)
	waitFor(t, "stop", 5*time.Second, func() bool { return n.State().Unsupported })
	if st := n.State(); st.Ready || st.Round != at-1 {
		t.Fatalf("stopped: ready %v round %d, want round %d", st.Ready, st.Round, at-1)
	}
	paths, _ := fake.Requests()
	before := paths["/ready"]
	time.Sleep(500 * time.Millisecond)
	paths, _ = fake.Requests()
	if paths["/ready"] != before {
		t.Errorf("/ready called %d times while stopped", paths["/ready"]-before)
	}

	// Someone else's /ready call logs the error and its dump. The dump is
	// no log line of its own.
	for range 2 {
		res, err := http.Get(fake.URL() + "/ready")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	count := func(prefix string) int {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		k := 0
		for _, l := range sink.lines {
			if strings.HasPrefix(l.Template, prefix) {
				k++
			}
		}
		return k
	}
	waitFor(t, "error lines", 5*time.Second, func() bool { return count("stopped at an unsupported round") == 2 })
	if k := count("[Stack]"); k != 0 {
		t.Errorf("%d stack dump lines kept", k)
	}

	// The upgrade is cancelled, as if algod were replaced by one that
	// supports it: the next status read clears both.
	fake.UnsupportedUpgrade(0)
	waitFor(t, "running again", 5*time.Second, func() bool { st := n.State(); return !st.Unsupported && st.UpgradeRound == 0 && st.Ready })
}

// The dump line adds nothing to the level counts, so an error with a dump
// counts once toward the error rate.
func TestStackLineCountsNothing(t *testing.T) {
	c := newLogCounts(10, 10)
	c.add(&logparse.Line{Kind: logparse.KindStack, Level: "error"})
	c.add(&logparse.Line{Kind: logparse.KindTemplate, Level: "error", Template: "stopped at an unsupported round"})
	if c.levels["error"] != 1 || c.errMinute != 1 || len(c.templates) != 1 {
		t.Errorf("levels %v, errors this minute %v, templates %v", c.levels, c.errMinute, c.templates)
	}
}
