package load

import (
	"sort"
	"sync"
	"time"
)

// Outcome is how one request ended.
type Outcome string

const (
	OutcomeOK          Outcome = "ok"
	OutcomeRateLimited Outcome = "rate_limited"
	OutcomeError       Outcome = "error"
	OutcomeBlocked     Outcome = "blocked" // NeMo Guardrails stopped it with a rail (HTTP 200, refusal reply)
)

// Run states.
const (
	StateRunning  = "running"
	StateDraining = "draining" // duration is over; in-flight requests are finishing
	StateFinished = "finished"
	StateStopped  = "stopped"
)

// Stream states.
const (
	StreamIdle      = "idle"
	StreamStreaming = "streaming"
	StreamWaiting   = "waiting" // backing off after a 429
	StreamDone      = "done"
)

const (
	historyLen = 40
	eventsLen  = 50
	previewLen = 80
)

// Result is one finished request.
type Result struct {
	Outcome          Outcome
	Status           int
	TTFT             time.Duration // 0 if no token arrived
	PromptTokens     int
	CompletionTokens int
	Estimated        bool // tokens counted from text because the endpoint sent no usage
	Headers          map[string]string
	Body             string // error excerpt, or the rail that blocked the request
	UpstreamLimited  bool   // NeMo "Internal server error": a MaaS 429 behind NeMo or a NeMo error
	RetryAfter       time.Duration
}

type Summary struct {
	State            string  `json:"state"`
	ElapsedSec       float64 `json:"elapsed_sec"`
	DurationSec      float64 `json:"duration_sec"`
	Sent             int     `json:"sent"`
	InFlight         int     `json:"in_flight"`
	OK               int     `json:"ok"`
	RateLimited      int     `json:"rate_limited"`
	Errors           int     `json:"errors"`
	Blocked          int     `json:"blocked"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	TotalTokens      int     `json:"total_tokens"`
	TokensEstimated  bool    `json:"tokens_estimated"`
	TTFTP50Ms        float64 `json:"ttft_p50_ms"`
	TTFTP95Ms        float64 `json:"ttft_p95_ms"`
}

// Bucket aggregates the requests that finished in one second of the run.
type Bucket struct {
	T           int `json:"t"`
	OK          int `json:"ok"`
	RateLimited int `json:"rate_limited"`
	Errors      int `json:"errors"`
	Blocked     int `json:"blocked"`
	Tokens      int `json:"tokens"`
}

type StreamState struct {
	ID         int       `json:"id"`
	State      string    `json:"state"`
	Requests   int       `json:"requests"`
	LastStatus int       `json:"last_status"`
	Tokens     int       `json:"tokens"`
	TTFTMs     float64   `json:"ttft_ms"`
	Preview    string    `json:"preview"` // the reply in progress, else the last one
	Blocked    bool      `json:"blocked"` // Preview names the rail that blocked the last request
	History    []Outcome `json:"history"`
	newReply   bool      // a request started: its first chunk replaces the previous reply
}

// Event is a request that did not succeed.
type Event struct {
	T               float64           `json:"t"`
	Stream          int               `json:"stream"`
	Outcome         Outcome           `json:"outcome"`
	Status          int               `json:"status"`
	Headers         map[string]string `json:"headers,omitempty"`
	Body            string            `json:"body,omitempty"`
	UpstreamLimited bool              `json:"upstream_limited,omitempty"`
}

type Snapshot struct {
	ID       string        `json:"id"`
	Target   Target        `json:"target"`
	Model    string        `json:"model"`
	Streams  []StreamState `json:"streams"`
	Summary  Summary       `json:"summary"`
	Timeline []Bucket      `json:"timeline"`
	Events   []Event       `json:"events"`
}

// Stats collects results from all stream workers of a run.
type Stats struct {
	mu       sync.Mutex
	start    time.Time
	duration time.Duration
	end      time.Time
	summary  Summary
	ttfts    []float64
	timeline []Bucket
	streams  []StreamState
	events   []Event
}

func NewStats(streams int, duration time.Duration, now time.Time) *Stats {
	s := &Stats{start: now, duration: duration, streams: make([]StreamState, streams)}
	for i := range s.streams {
		s.streams[i] = StreamState{ID: i + 1, State: StreamIdle, History: []Outcome{}}
	}
	s.summary.State = StateRunning
	return s
}

// Advance moves the run from one state to another, only if it is still in
// from. It reports whether it did, so concurrent transitions (Stop racing the
// natural end of a run) settle on exactly one final state.
func (s *Stats) Advance(from, to string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.summary.State != from {
		return false
	}
	s.setStateLocked(to, now)
	return true
}

// End sets a final state (finished or stopped) unless the run already has one.
func (s *Stats) End(state string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if isFinal(s.summary.State) {
		return false
	}
	s.setStateLocked(state, now)
	return true
}

func (s *Stats) setStateLocked(state string, now time.Time) {
	s.summary.State = state
	if isFinal(state) {
		s.end = now
		for i := range s.streams {
			s.streams[i].State = StreamDone
		}
	}
}

func isFinal(state string) bool { return state == StateFinished || state == StateStopped }

func (s *Stats) State() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.summary.State
}

func (s *Stats) RequestStarted(stream int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &s.streams[stream]
	st.State = StreamStreaming
	// Keep the last reply on show until the next one sends text: NeMo replies arrive whole,
	// and clearing here would blank the preview for all but a moment between requests.
	st.newReply = true
	s.summary.Sent++
	s.summary.InFlight++
}

// Chunk appends streamed text to the stream's live preview.
func (s *Stats) Chunk(stream int, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &s.streams[stream]
	if st.newReply {
		st.Preview, st.newReply, st.Blocked = "", false, false
	}
	p := []rune(st.Preview + text)
	if len(p) > previewLen {
		p = p[len(p)-previewLen:]
	}
	st.Preview = string(p)
}

// RequestAborted undoes RequestStarted for a request cancelled by Stop.
func (s *Stats) RequestAborted(stream int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.summary.Sent--
	s.summary.InFlight--
	s.streams[stream].State = StreamDone
}

func (s *Stats) RequestFinished(stream int, r Result, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.summary.InFlight--
	tokens := r.PromptTokens + r.CompletionTokens
	s.summary.PromptTokens += r.PromptTokens
	s.summary.CompletionTokens += r.CompletionTokens
	s.summary.TotalTokens += tokens
	if r.Estimated {
		s.summary.TokensEstimated = true
	}

	sec := int(now.Sub(s.start) / time.Second)
	for len(s.timeline) <= sec {
		s.timeline = append(s.timeline, Bucket{T: len(s.timeline)})
	}
	b := &s.timeline[sec]
	b.Tokens += tokens

	st := &s.streams[stream]
	st.Requests++
	st.LastStatus = r.Status
	st.Tokens += tokens
	st.History = append(st.History, r.Outcome)
	if len(st.History) > historyLen {
		st.History = st.History[len(st.History)-historyLen:]
	}
	st.State = StreamIdle
	if st.newReply {
		// Finished without text (an error, a 429, an empty reply): don't leave the
		// previous request's reply or "Blocked by" on show next to this outcome.
		st.Preview, st.newReply, st.Blocked = "", false, false
	}
	ended := isFinal(s.summary.State)
	defer func() {
		if ended {
			st.State = StreamDone
		}
	}()

	switch r.Outcome {
	case OutcomeOK:
		s.summary.OK++
		b.OK++
		if r.TTFT > 0 {
			ms := float64(r.TTFT) / float64(time.Millisecond)
			s.ttfts = append(s.ttfts, ms)
			st.TTFTMs = ms
		}
		return
	case OutcomeBlocked:
		// Expected with a harmful prompt, so not an event; the preview names the rail.
		s.summary.Blocked++
		b.Blocked++
		st.Preview, st.Blocked = "Blocked by "+r.Body, true
		return
	case OutcomeRateLimited:
		s.summary.RateLimited++
		b.RateLimited++
		st.State = StreamWaiting
	default:
		s.summary.Errors++
		b.Errors++
		if r.UpstreamLimited {
			st.State = StreamWaiting
		}
	}
	s.events = append(s.events, Event{
		T:               now.Sub(s.start).Seconds(),
		Stream:          stream + 1,
		Outcome:         r.Outcome,
		Status:          r.Status,
		Headers:         r.Headers,
		Body:            r.Body,
		UpstreamLimited: r.UpstreamLimited,
	})
	if len(s.events) > eventsLen {
		s.events = s.events[len(s.events)-eventsLen:]
	}
}

func (s *Stats) Snapshot(now time.Time) Snapshot {
	snap, ttfts := s.copyLocked(now)
	// Sort once, after releasing the lock, so workers are not blocked behind it.
	sort.Float64s(ttfts)
	snap.Summary.TTFTP50Ms = percentile(ttfts, 0.50)
	snap.Summary.TTFTP95Ms = percentile(ttfts, 0.95)
	return snap
}

func (s *Stats) copyLocked(now time.Time) (Snapshot, []float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := s.summary
	end := now
	if !s.end.IsZero() {
		end = s.end
	}
	sum.ElapsedSec = end.Sub(s.start).Seconds()
	sum.DurationSec = s.duration.Seconds()

	// Copies are made with make, not append to nil, so empty lists encode as [] rather than null.
	streams := make([]StreamState, len(s.streams))
	for i, st := range s.streams {
		st.History = append(make([]Outcome, 0, len(st.History)), st.History...)
		streams[i] = st
	}
	// Pad the timeline up to now so idle seconds show as gaps, not missing points.
	timeline := append(make([]Bucket, 0, len(s.timeline)+1), s.timeline...)
	for len(timeline) <= int(sum.ElapsedSec) {
		timeline = append(timeline, Bucket{T: len(timeline)})
	}
	events := make([]Event, len(s.events))
	for i := range s.events {
		events[len(s.events)-1-i] = s.events[i] // newest first
	}
	ttfts := append(make([]float64, 0, len(s.ttfts)), s.ttfts...)
	return Snapshot{Streams: streams, Summary: sum, Timeline: timeline, Events: events}, ttfts
}

// percentile reads the p-th percentile from sorted values.
func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	return values[int(p*float64(len(values)-1)+0.5)]
}
