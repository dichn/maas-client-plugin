package load

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestStatsAggregates(t *testing.T) {
	start := time.Now()
	s := NewStats(2, time.Minute, start)

	s.RequestStarted(0)
	s.Chunk(0, "hello")
	s.RequestFinished(0, Result{Outcome: OutcomeOK, Status: 200, TTFT: 100 * time.Millisecond, PromptTokens: 5, CompletionTokens: 10}, start.Add(500*time.Millisecond))
	s.RequestStarted(1)
	s.RequestFinished(1, Result{Outcome: OutcomeRateLimited, Status: 429, Headers: map[string]string{"retry-after": "2"}}, start.Add(2500*time.Millisecond))

	snap := s.Snapshot(start.Add(3 * time.Second))
	sum := snap.Summary
	if sum.Sent != 2 || sum.OK != 1 || sum.RateLimited != 1 || sum.InFlight != 0 || sum.TotalTokens != 15 || sum.TTFTP50Ms != 100 {
		t.Fatalf("summary = %+v", sum)
	}
	if len(snap.Timeline) != 4 || snap.Timeline[0].OK != 1 || snap.Timeline[0].Tokens != 15 || snap.Timeline[2].RateLimited != 1 {
		t.Fatalf("timeline = %+v", snap.Timeline)
	}
	if snap.Streams[0].Preview != "hello" || snap.Streams[0].State != StreamIdle || snap.Streams[1].State != StreamWaiting {
		t.Fatalf("streams = %+v", snap.Streams)
	}
	if len(snap.Events) != 1 || snap.Events[0].Stream != 2 || snap.Events[0].Headers["retry-after"] != "2" {
		t.Fatalf("events = %+v", snap.Events)
	}
}

func TestStatsCapsHistoryAndEvents(t *testing.T) {
	start := time.Now()
	s := NewStats(1, time.Minute, start)
	for i := 0; i < 100; i++ {
		s.RequestStarted(0)
		s.RequestFinished(0, Result{Outcome: OutcomeError, Status: 500}, start)
	}
	snap := s.Snapshot(start)
	if len(snap.Streams[0].History) != historyLen || len(snap.Events) != eventsLen {
		t.Fatalf("history=%d events=%d", len(snap.Streams[0].History), len(snap.Events))
	}
}

func TestStatsPreviewKeepsTail(t *testing.T) {
	s := NewStats(1, time.Minute, time.Now())
	for i := 0; i < 30; i++ {
		s.Chunk(0, "abcdef")
	}
	if p := []rune(s.Snapshot(time.Now()).Streams[0].Preview); len(p) != previewLen {
		t.Fatalf("preview length %d", len(p))
	}
}

func TestPercentile(t *testing.T) {
	if p := percentile([]float64{1, 2, 3, 4, 5}, 0.5); p != 3 {
		t.Fatalf("p50 = %v", p)
	}
	if p := percentile(nil, 0.95); p != 0 {
		t.Fatalf("empty = %v", p)
	}
}

// The UI maps over these lists, so a fresh run must encode them as [], never null.
func TestSnapshotOfFreshRunHasNoNullLists(t *testing.T) {
	start := time.Now()
	b, err := json.Marshal(NewStats(2, time.Minute, start).Snapshot(start))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "null") {
		t.Fatalf("snapshot has null: %s", b)
	}
}

func TestEndSettlesOnOneFinalState(t *testing.T) {
	now := time.Now()
	s := NewStats(1, time.Minute, now)
	if !s.Advance(StateRunning, StateDraining, now) || s.Advance(StateRunning, StateDraining, now) {
		t.Fatal("Advance must apply exactly once")
	}
	if !s.End(StateStopped, now) || s.End(StateFinished, now) || s.State() != StateStopped {
		t.Fatalf("state = %s", s.State())
	}
	if s.Advance(StateRunning, StateDraining, now) {
		t.Fatal("Advance out of a final state")
	}
}

func TestStreamStaysDoneAfterEnd(t *testing.T) {
	now := time.Now()
	s := NewStats(1, time.Minute, now)
	s.RequestStarted(0)
	s.End(StateStopped, now)
	s.RequestFinished(0, Result{Outcome: OutcomeRateLimited, Status: 429}, now) // completed just before cancel
	if st := s.Snapshot(now).Streams[0].State; st != StreamDone {
		t.Fatalf("stream state = %s", st)
	}
}
