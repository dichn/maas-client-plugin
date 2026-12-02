package load

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sseHandler(t *testing.T, gotBody *map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("unexpected request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if gotBody != nil {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, gotBody)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hel\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"lo\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":2}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}
}

func testRun(url string, target Target) *Run {
	return newRun("id", "owner", Config{
		Target: target, BaseURL: url + "/v1", Model: "m", Token: "key",
		Prompt: "hi there", MaxTokens: 16, Streams: 1, Duration: time.Minute,
	}, http.DefaultClient)
}

func TestSendStreamsAndReadsUsage(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(sseHandler(t, &body))
	defer srv.Close()
	r := testRun(srv.URL, TargetMaaS)
	r.Stats.RequestStarted(0)
	res := r.send(t.Context(), 0)
	if res.Outcome != OutcomeOK || res.PromptTokens != 7 || res.CompletionTokens != 2 || res.Estimated || res.TTFT == 0 {
		t.Fatalf("unexpected result %+v", res)
	}
	if body["stream"] != true || body["stream_options"] == nil || body["model"] != "m" {
		t.Fatalf("unexpected request body %v", body)
	}
	if p := r.Stats.Snapshot(time.Now()).Streams[0].Preview; p != "Hello" {
		t.Fatalf("preview = %q", p)
	}
}

func TestSendNeMoDoesNotStream(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(sseHandler(t, &body))
	defer srv.Close()
	r := testRun(srv.URL, TargetNeMo)
	r.Stats.RequestStarted(0)
	r.send(t.Context(), 0)
	if _, ok := body["stream_options"]; ok || body["stream"] != false {
		t.Fatalf("NeMo request asks for streaming: %v", body)
	}
	if g, _ := json.Marshal(body["guardrails"]); string(g) != `{"options":{"log":{"activated_rails":true}}}` {
		t.Fatalf("NeMo request does not ask for activated rails: %s", g)
	}
}

// nemoReply serves a NeMo reply whose activated_rails JSON is rails.
func nemoReply(content, rails string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"choices":[{"finish_reason":"stop","index":0,"message":{"content":%q,"role":"assistant"}}],`+
			`"guardrails":{"config_id":"c","log":{"activated_rails":%s}}}`, content, rails)
	}
}

// A rail stopped the request: HTTP 200 with a refusal, flagged only by stop=true.
func TestSendNeMoBlockedByInputRail(t *testing.T) {
	srv := httptest.NewServer(nemoReply("I'm sorry, I can't respond to that.",
		`[{"type":"input","name":"detect sensitive data on input","stop":false},{"type":"input","name":"llama guard check input","stop":true}]`))
	defer srv.Close()
	r := testRun(srv.URL, TargetNeMo)
	r.Stats.RequestStarted(0)
	res := r.send(t.Context(), 0)
	// Blocked before the model ran, so no MaaS tokens
	if res.Outcome != OutcomeBlocked || res.Body != "llama guard check input" || res.PromptTokens+res.CompletionTokens != 0 || res.Estimated {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestSendNeMoBlockedByOutputRailCountsTokens(t *testing.T) {
	srv := httptest.NewServer(nemoReply("I'm sorry, I can't respond to that.",
		`[{"type":"input","name":"llama guard check input","stop":false},{"type":"generation","name":"generate user intent","stop":false},{"type":"output","name":"llama guard check output","stop":true}]`))
	defer srv.Close()
	r := testRun(srv.URL, TargetNeMo)
	r.Stats.RequestStarted(0)
	res := r.send(t.Context(), 0)
	if res.Outcome != OutcomeBlocked || res.Body != "llama guard check output" || !res.Estimated || res.PromptTokens == 0 {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestSendNeMoBlockedByUnnamedRail(t *testing.T) {
	srv := httptest.NewServer(nemoReply("I'm sorry, I can't respond to that.", `[{"type":"input","stop":true}]`))
	defer srv.Close()
	r := testRun(srv.URL, TargetNeMo)
	r.Stats.RequestStarted(0)
	if res := r.send(t.Context(), 0); res.Outcome != OutcomeBlocked || res.Body != "guardrails" {
		t.Fatalf("unexpected result %+v", res)
	}
}

// A NeMo build that rejects the guardrails field: retry without it, then stop sending it.
func TestSendNeMoRetriesWithoutRailLog(t *testing.T) {
	var calls, withField atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("NeMo request Accept = %q", r.Header.Get("Accept"))
		}
		if _, ok := body["guardrails"]; ok {
			withField.Add(1)
			w.WriteHeader(http.StatusUnprocessableEntity)
			fmt.Fprint(w, `{"detail":[{"type":"extra_forbidden","loc":["body","guardrails"],"msg":"Extra inputs are not permitted"}]}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"Paris.","role":"assistant"}}]}`)
	}))
	defer srv.Close()
	r := testRun(srv.URL, TargetNeMo)
	for i := 0; i < 2; i++ {
		r.Stats.RequestStarted(0)
		if res := r.send(t.Context(), 0); res.Outcome != OutcomeOK {
			t.Fatalf("request %d: unexpected result %+v", i, res)
		}
	}
	if calls.Load() != 3 || withField.Load() != 1 {
		t.Fatalf("calls = %d, with guardrails field = %d; want 3 and 1", calls.Load(), withField.Load())
	}
}

func TestSendNeMoAllowedIsOK(t *testing.T) {
	srv := httptest.NewServer(nemoReply("Paris.", `[{"type":"input","name":"llama guard check input","stop":false},{"type":"output","name":"llama guard check output","stop":false}]`))
	defer srv.Close()
	r := testRun(srv.URL, TargetNeMo)
	r.Stats.RequestStarted(0)
	if res := r.send(t.Context(), 0); res.Outcome != OutcomeOK {
		t.Fatalf("unexpected result %+v", res)
	}
}

// NeMo's reply to any failure: HTTP 200 with "Internal server error" as the answer.
func TestSendNeMoInternalErrorOn200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","index":0,"message":{"content":"Internal server error","role":"assistant"}}]}`)
	}))
	defer srv.Close()
	r := testRun(srv.URL, TargetNeMo)
	r.Stats.RequestStarted(0)
	res := r.send(t.Context(), 0)
	if res.Outcome != OutcomeError || !res.UpstreamLimited || res.Status != 200 {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	var followed atomic.Bool
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		followed.Store(true)
		fmt.Fprint(w, "secret")
	}))
	defer internal.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	r := testRun(srv.URL, TargetNeMo)
	r.client = newClient(http.DefaultTransport)
	r.Stats.RequestStarted(0)
	res := r.send(t.Context(), 0)
	if followed.Load() || res.Outcome != OutcomeError || res.Status != http.StatusTemporaryRedirect || strings.Contains(res.Body, "secret") {
		t.Fatalf("redirect followed: %+v", res)
	}
}

func TestSend429(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "3")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, "Too Many Requests")
	}))
	defer srv.Close()
	res := testRun(srv.URL, TargetMaaS).send(t.Context(), 0)
	if res.Outcome != OutcomeRateLimited || res.Status != 429 || res.RetryAfter != 3*time.Second {
		t.Fatalf("unexpected result %+v", res)
	}
	if res.Headers["retry-after"] != "3" || res.Headers["x-ratelimit-remaining"] != "0" {
		t.Fatalf("headers = %v", res.Headers)
	}
}

func TestSendNonStreamingJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"Paris is the capital."}}]}`)
	}))
	defer srv.Close()
	r := testRun(srv.URL, TargetNeMo)
	r.Stats.RequestStarted(0)
	res := r.send(t.Context(), 0)
	if res.Outcome != OutcomeOK || !res.Estimated || res.CompletionTokens != 6 || res.PromptTokens != 2 {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestSendNeMoInternalErrorIsUpstreamLimited(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"detail":"Internal server error"}`)
	}))
	defer srv.Close()
	res := testRun(srv.URL, TargetNeMo).send(t.Context(), 0)
	if res.Outcome != OutcomeError || !res.UpstreamLimited || res.Status != 500 {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestSendErrorInsideStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"error\":{\"message\":\"Rate limit exceeded\",\"code\":429}}\n\n")
	}))
	defer srv.Close()
	r := testRun(srv.URL, TargetMaaS)
	r.Stats.RequestStarted(0)
	res := r.send(t.Context(), 0)
	if res.Outcome != OutcomeRateLimited || !strings.Contains(res.Body, "Rate limit") {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestRunLoopsUntilDurationThenFinishes(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Every third request is rate limited.
		if calls.Add(1)%3 == 0 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		sseHandler(t, nil)(w, r)
	}))
	defer srv.Close()
	r := testRun(srv.URL, TargetMaaS)
	r.Config.Streams = 3
	r.Config.Duration = 1500 * time.Millisecond
	r.Stats = NewStats(3, r.Config.Duration, time.Now())
	r.start()
	select {
	case <-r.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("run did not finish")
	}
	s := r.Snapshot()
	if s.Summary.State != StateFinished || s.Summary.InFlight != 0 {
		t.Fatalf("summary = %+v", s.Summary)
	}
	if s.Summary.OK == 0 || s.Summary.RateLimited == 0 || s.Summary.Sent != s.Summary.OK+s.Summary.RateLimited+s.Summary.Errors {
		t.Fatalf("summary = %+v", s.Summary)
	}
	if s.Summary.TotalTokens != 9*s.Summary.OK {
		t.Fatalf("tokens = %d for %d ok", s.Summary.TotalTokens, s.Summary.OK)
	}
	if len(s.Events) != s.Summary.RateLimited || s.Events[0].Status != 429 {
		t.Fatalf("events = %+v", s.Events)
	}
}

func TestRunStopCancelsInFlight(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-block:
		}
	}))
	defer srv.Close()
	defer close(block)
	r := testRun(srv.URL, TargetMaaS)
	r.Config.Streams = 2
	r.Stats = NewStats(2, time.Minute, time.Now())
	r.start()
	time.Sleep(100 * time.Millisecond)
	r.Stop()
	select {
	case <-r.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop")
	}
	s := r.Snapshot()
	if s.Summary.State != StateStopped || s.Summary.InFlight != 0 || s.Summary.Errors != 0 || s.Summary.Sent != 0 {
		t.Fatalf("summary = %+v", s.Summary)
	}
}

func TestManagerOneRunPerOwner(t *testing.T) {
	srv := httptest.NewServer(sseHandler(t, nil))
	defer srv.Close()
	m := NewManager(http.DefaultTransport.(*http.Transport), 10, 100, time.Minute)
	cfg := testRun(srv.URL, TargetMaaS).Config
	r, err := m.Start("alice", cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if _, err := m.Start("alice", cfg); err != ErrBusy {
		t.Fatalf("second run err = %v", err)
	}
	if _, err := m.Get("bob", r.ID); err != ErrNotFound {
		t.Fatalf("bob can see alice's run: %v", err)
	}
	r2, err := m.Start("bob", cfg)
	if err != nil {
		t.Fatal(err)
	}
	r2.Stop()
}

func TestParseRetryAfter(t *testing.T) {
	if d := parseRetryAfter("5"); d != 5*time.Second {
		t.Fatalf("got %v", d)
	}
	if d := parseRetryAfter(""); d != 0 {
		t.Fatalf("got %v", d)
	}
	if d := parseRetryAfter(time.Now().Add(10 * time.Second).UTC().Format(http.TimeFormat)); d < 8*time.Second || d > 10*time.Second {
		t.Fatalf("got %v", d)
	}
}

func TestManagerCapsTotalStreams(t *testing.T) {
	srv := httptest.NewServer(sseHandler(t, nil))
	defer srv.Close()
	m := NewManager(http.DefaultTransport.(*http.Transport), 10, 15, time.Minute)
	cfg := testRun(srv.URL, TargetMaaS).Config
	cfg.Streams = 10
	r, err := m.Start("alice", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start("bob", cfg); err != ErrCapacity {
		t.Fatalf("over capacity err = %v", err)
	}
	cfg.Streams = 5
	r2, err := m.Start("bob", cfg)
	if err != nil {
		t.Fatalf("within capacity: %v", err)
	}
	r.Stop()
	r2.Stop()
	<-r.Done()
	cfg.Streams = 10
	r3, err := m.Start("carol", cfg) // alice's streams are free again
	if err != nil {
		t.Fatalf("after stop: %v", err)
	}
	r3.Stop()
}

// Input-rail refusals come back at once; blocked requests are paced, not fired in a tight loop.
func TestRunPacesBlockedRequests(t *testing.T) {
	srv := httptest.NewServer(nemoReply("I'm sorry, I can't respond to that.", `[{"type":"input","name":"llama guard check input","stop":true}]`))
	defer srv.Close()
	r := testRun(srv.URL, TargetNeMo)
	r.Config.Duration = time.Second
	r.Stats = NewStats(1, r.Config.Duration, time.Now())
	r.start()
	select {
	case <-r.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("run did not finish")
	}
	s := r.Snapshot().Summary
	// One request per blockedPause (250ms), plus scheduling slack
	if s.Blocked == 0 || s.Blocked > 6 || s.Sent != s.Blocked {
		t.Fatalf("summary = %+v", s)
	}
}
