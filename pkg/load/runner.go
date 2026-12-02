// Package load runs concurrent streaming chat requests against an
// OpenAI-compatible endpoint (the MaaS gateway, or NeMo Guardrails in front of
// it) and aggregates the results so the UI can show rate limiting live.
package load

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Target is the kind of endpoint a run sends to.
type Target string

const (
	TargetMaaS Target = "maas"
	TargetNeMo Target = "nemo"
)

const (
	requestTimeout  = 5 * time.Minute
	defaultBackoff  = time.Second
	blockedPause    = 250 * time.Millisecond // input-rail refusals return at once; pace the loop
	maxBackoff      = 30 * time.Second
	bodyExcerptLen  = 200
	maxResponseBody = 1 << 20
)

type Config struct {
	Target    Target
	BaseURL   string // OpenAI base URL, ending in /v1
	Model     string
	Token     string // bearer sent upstream: a MaaS API key or the user's OpenShift token
	Prompt    string
	MaxTokens int
	Streams   int
	Duration  time.Duration
}

// Run is one load run: Config.Streams workers that each send requests back to
// back until the duration is over (in-flight requests finish) or Stop is called.
type Run struct {
	ID      string
	Owner   string
	Config  Config
	Stats   *Stats
	client  *http.Client
	cancel  context.CancelFunc
	done    chan struct{}
	endedAt time.Time
	// noRailLog is set once NeMo rejects the guardrails request field (a NeMo build
	// that doesn't accept it): requests then go without it and blocks show as OK.
	noRailLog atomic.Bool
}

func newRun(id, owner string, cfg Config, client *http.Client) *Run {
	return &Run{
		ID:     id,
		Owner:  owner,
		Config: cfg,
		Stats:  NewStats(cfg.Streams, cfg.Duration, time.Now()),
		client: client,
		done:   make(chan struct{}),
	}
}

func (r *Run) start() {
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	deadline := time.Now().Add(r.Config.Duration)
	finished := make(chan struct{}, r.Config.Streams)
	for i := 0; i < r.Config.Streams; i++ {
		go func(stream int) {
			r.worker(ctx, stream, deadline)
			finished <- struct{}{}
		}(i)
	}
	go func() {
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		select {
		case <-timer.C:
			r.Stats.Advance(StateRunning, StateDraining, time.Now())
		case <-ctx.Done():
		}
	}()
	go func() {
		for i := 0; i < r.Config.Streams; i++ {
			<-finished
		}
		r.Stats.End(StateFinished, time.Now()) // no-op if Stop already ended it
		cancel()
		close(r.done)
	}()
}

// Stop cancels all in-flight requests and ends the run.
func (r *Run) Stop() {
	if r.Stats.End(StateStopped, time.Now()) { // no-op if the run already finished
		r.cancel()
	}
}

// Done is closed when every worker has exited.
func (r *Run) Done() <-chan struct{} { return r.done }

func (r *Run) Snapshot() Snapshot {
	s := r.Stats.Snapshot(time.Now())
	s.ID = r.ID
	s.Target = r.Config.Target
	s.Model = r.Config.Model
	return s
}

func (r *Run) worker(ctx context.Context, stream int, deadline time.Time) {
	for ctx.Err() == nil && time.Now().Before(deadline) {
		r.Stats.RequestStarted(stream)
		res := r.send(ctx, stream)
		if ctx.Err() != nil {
			r.Stats.RequestAborted(stream) // stopped mid-request: the result is meaningless
			return
		}
		r.Stats.RequestFinished(stream, res, time.Now())
		var wait time.Duration
		switch res.Outcome {
		case OutcomeOK:
			continue
		case OutcomeBlocked:
			wait = blockedPause
		default:
			// Back off after a 429 (or any error) so a limited endpoint is not hammered.
			wait = res.RetryAfter
			if wait <= 0 {
				wait = defaultBackoff
			}
		}
		if wait > maxBackoff {
			wait = maxBackoff
		}
		if remaining := time.Until(deadline); wait > remaining {
			wait = remaining
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// streams reports whether requests ask for an event stream. NeMo refuses stream=true
// when output rails are configured without output streaming (it answers "Internal
// server error"), so NeMo gets one reply per request.
func (r *Run) streams() bool { return r.Config.Target == TargetMaaS }

func (r *Run) requestBody(railLog bool) []byte {
	stream := r.streams()
	body := map[string]any{
		"model":      r.Config.Model,
		"messages":   []map[string]string{{"role": "user", "content": r.Config.Prompt}},
		"max_tokens": r.Config.MaxTokens,
		"stream":     stream,
	}
	// MaaS counts tokens from the usage field; NeMo's server rejects stream_options.
	if stream {
		body["stream_options"] = map[string]bool{"include_usage": true}
	} else if railLog {
		// NeMo then lists the rails that ran; a blocking rail has stop=true. Its reply
		// is an ordinary HTTP 200 refusal, so this is the only reliable way to tell.
		body["guardrails"] = map[string]any{"options": map[string]any{"log": map[string]bool{"activated_rails": true}}}
	}
	b, _ := json.Marshal(body)
	return b
}

// send makes one chat completion request and classifies the outcome.
func (r *Run) send(ctx context.Context, stream int) Result {
	railLog := !r.streams() && !r.noRailLog.Load()
	res := r.sendOnce(ctx, stream, railLog)
	if railLog && rejectsRailLog(res) {
		r.noRailLog.Store(true)
		res = r.sendOnce(ctx, stream, false)
	}
	return res
}

// rejectsRailLog reports a request validation error that names the guardrails
// field, as a server that doesn't accept it answers (for example FastAPI's 422).
func rejectsRailLog(res Result) bool {
	return (res.Status == http.StatusBadRequest || res.Status == http.StatusUnprocessableEntity) &&
		strings.Contains(res.Body, "guardrails")
}

func (r *Run) sendOnce(ctx context.Context, stream int, railLog bool) Result {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.Config.BaseURL+"/chat/completions", bytes.NewReader(r.requestBody(railLog)))
	if err != nil {
		return Result{Outcome: OutcomeError, Body: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	if r.streams() {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	if r.Config.Token != "" {
		req.Header.Set("Authorization", "Bearer "+r.Config.Token)
	}

	start := time.Now()
	resp, err := r.client.Do(req)
	if err != nil {
		return Result{Outcome: OutcomeError, Body: excerpt(err.Error())}
	}
	defer resp.Body.Close()

	res := Result{Status: resp.StatusCode, Headers: rateLimitHeaders(resp.Header)}
	res.RetryAfter = parseRetryAfter(resp.Header.Get("Retry-After"))

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))
		res.Body = excerpt(string(data))
		res.Outcome = r.classifyError(resp.StatusCode, res.Body)
		res.UpstreamLimited = r.upstreamLimited(res.Outcome, res.Body)
		return res
	}

	var text strings.Builder
	var usage *usageJSON
	var streamErr string
	var stopRail *railJSON
	if strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		usage, streamErr = parseSSE(resp.Body, func(delta string) {
			if res.TTFT == 0 {
				res.TTFT = time.Since(start)
			}
			text.WriteString(delta)
			r.Stats.Chunk(stream, delta)
		})
	} else {
		// Non-streaming reply (NeMo); TTFT is then the time to the whole reply.
		data, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))
		var c completionJSON
		if err := json.Unmarshal(data, &c); err != nil {
			streamErr = excerpt(string(data))
		} else {
			res.TTFT = time.Since(start)
			usage = c.Usage
			if c.Error != nil {
				streamErr = c.Error.String()
			}
			stopRail = c.stopRail()
			if len(c.Choices) > 0 && c.Choices[0].Message != nil {
				text.WriteString(c.Choices[0].Message.Content)
				r.Stats.Chunk(stream, c.Choices[0].Message.Content)
			}
		}
	}
	if ctx.Err() != nil && streamErr == "" {
		streamErr = ctx.Err().Error()
	}

	switch {
	case usage != nil:
		res.PromptTokens = usage.PromptTokens
		res.CompletionTokens = usage.CompletionTokens
	case stopRail != nil && stopRail.Type == "input":
		// Blocked before the main model was called, so it used no tokens. A guard model
		// served through MaaS does use some, but NeMo doesn't report them.
	default:
		// No usage reported: estimate ~4 characters per token. After an output-rail block
		// this counts the refusal, not the model's answer it replaced, so it undercounts.
		res.Estimated = true
		res.PromptTokens = (len(r.Config.Prompt) + 3) / 4
		res.CompletionTokens = (text.Len() + 3) / 4
	}

	switch {
	case streamErr != "":
		res.Body = excerpt(streamErr)
		res.Outcome = r.classifyError(0, streamErr)
	case r.Config.Target == TargetNeMo && strings.Contains(text.String(), "Internal server error"):
		// NeMo turns any failure (a MaaS 429 among them) into this text, even on HTTP 200.
		res.Body = excerpt(text.String())
		res.Outcome = OutcomeError
	case stopRail != nil:
		res.Body = stopRail.Name
		if res.Body == "" {
			res.Body = "guardrails"
		}
		res.Outcome = OutcomeBlocked
	default:
		res.Outcome = OutcomeOK
	}
	res.UpstreamLimited = r.upstreamLimited(res.Outcome, res.Body)
	return res
}

func (r *Run) classifyError(status int, body string) Outcome {
	if status == http.StatusTooManyRequests {
		return OutcomeRateLimited
	}
	lower := strings.ToLower(body)
	if strings.Contains(lower, "too many requests") || strings.Contains(lower, "rate limit") || strings.Contains(lower, " 429") {
		return OutcomeRateLimited
	}
	return OutcomeError
}

// upstreamLimited reports a NeMo "Internal server error". NeMo reports every
// failure this way, so it may be a MaaS 429 behind NeMo or an error in NeMo
// itself; only the NeMo pod logs tell which.
func (r *Run) upstreamLimited(o Outcome, body string) bool {
	return r.Config.Target == TargetNeMo && o == OutcomeError && strings.Contains(body, "Internal server error")
}

type usageJSON struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

type errorJSON struct {
	Message string `json:"message"`
	Code    any    `json:"code"`
}

func (e *errorJSON) String() string {
	if e.Code != nil {
		return fmt.Sprintf("%v: %s", e.Code, e.Message)
	}
	return e.Message
}

type completionJSON struct {
	Choices []struct {
		Delta *struct {
			Content string `json:"content"`
		} `json:"delta"`
		Message *struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage      *usageJSON `json:"usage"`
	Error      *errorJSON `json:"error"`
	Guardrails *struct {
		Log *struct {
			ActivatedRails []railJSON `json:"activated_rails"`
		} `json:"log"`
	} `json:"guardrails"`
}

// railJSON is one entry of NeMo's guardrails.log.activated_rails.
type railJSON struct {
	Type string `json:"type"` // input, output, ...
	Name string `json:"name"` // the flow, for example "llama guard check input"
	Stop bool   `json:"stop"` // this rail ended the conversation
}

// stopRail returns the NeMo rail that blocked the request, or nil.
func (c *completionJSON) stopRail() *railJSON {
	if c.Guardrails == nil || c.Guardrails.Log == nil {
		return nil
	}
	for i := range c.Guardrails.Log.ActivatedRails {
		if c.Guardrails.Log.ActivatedRails[i].Stop {
			return &c.Guardrails.Log.ActivatedRails[i]
		}
	}
	return nil
}

// parseSSE reads an OpenAI chat completion event stream, calling onDelta for
// each content chunk. It returns the usage from the final chunk (if sent) and
// any error reported inside the stream.
func parseSSE(body io.Reader, onDelta func(string)) (*usageJSON, string) {
	var usage *usageJSON
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64*1024), maxResponseBody)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var c completionJSON
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			continue
		}
		if c.Error != nil {
			return usage, c.Error.String()
		}
		if c.Usage != nil {
			usage = c.Usage
		}
		if len(c.Choices) > 0 && c.Choices[0].Delta != nil && c.Choices[0].Delta.Content != "" {
			onDelta(c.Choices[0].Delta.Content)
		}
	}
	if err := sc.Err(); err != nil {
		return usage, err.Error()
	}
	return usage, ""
}

// rateLimitHeaders keeps the response headers that explain rate limiting.
func rateLimitHeaders(h http.Header) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		lk := strings.ToLower(k)
		if lk == "retry-after" || strings.HasPrefix(lk, "x-ratelimit") || strings.HasPrefix(lk, "ratelimit") ||
			lk == "x-envoy-ratelimited" {
			out[lk] = strings.Join(v, ", ")
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return time.Until(t)
	}
	return 0
}

func excerpt(s string) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > bodyExcerptLen {
		return string(r[:bodyExcerptLen]) + "…"
	}
	return s
}
