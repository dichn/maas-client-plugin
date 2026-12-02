package load

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"sync"
	"time"
)

// Runs are kept this long after they end so the UI can still read the result.
const retention = 10 * time.Minute

var (
	ErrBusy     = errors.New("you already have a run in progress")
	ErrNotFound = errors.New("run not found")
	ErrCapacity = errors.New("the plugin is at its limit of concurrent streams across all users; try fewer streams or wait for other runs to end")
)

// Manager owns the in-memory runs. Each user (identified by a hash of their
// token) may have one active run at a time and can only see their own runs.
// Active runs together may use at most MaxTotalStreams streams.
type Manager struct {
	MaxStreams      int // per run
	MaxTotalStreams int // across all active runs
	MaxDuration     time.Duration

	base *http.Transport
	mu   sync.Mutex
	runs map[string]*Run
}

// NewManager clones base (TLS settings, proxy) into a separate connection pool
// for each run, so runs don't queue behind each other for connections.
func NewManager(base *http.Transport, maxStreams, maxTotalStreams int, maxDuration time.Duration) *Manager {
	return &Manager{
		MaxStreams:      maxStreams,
		MaxTotalStreams: maxTotalStreams,
		MaxDuration:     maxDuration,
		base:            base,
		runs:            map[string]*Run{},
	}
}

// Owner derives a stable, non-reversible owner id from a bearer token.
func Owner(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (m *Manager) Start(owner string, cfg Config) (*Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gcLocked()
	active := 0
	for _, r := range m.runs {
		if r.ended() {
			continue
		}
		if r.Owner == owner {
			return nil, ErrBusy
		}
		active += r.Config.Streams
	}
	if active+cfg.Streams > m.MaxTotalStreams {
		return nil, ErrCapacity
	}
	t := m.base.Clone()
	t.MaxConnsPerHost = cfg.Streams
	t.MaxIdleConnsPerHost = cfg.Streams
	r := newRun(newID(), owner, cfg, newClient(t))
	m.runs[r.ID] = r
	r.start()
	go func() {
		<-r.Done()
		t.CloseIdleConnections()
	}()
	return r, nil
}

// newClient returns the HTTP client for one run. It does not follow redirects:
// URLs are validated before a run starts (NeMo routes must be under the apps
// domain), and a redirect would let a route send the backend anywhere.
// No client timeout: streamed replies can be long; each request has its own deadline.
func newClient(t http.RoundTripper) *http.Client {
	return &http.Client{
		Transport: t,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (m *Manager) Get(owner, id string) (*Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gcLocked()
	r, ok := m.runs[id]
	if !ok || r.Owner != owner {
		return nil, ErrNotFound
	}
	return r, nil
}

// Latest returns the owner's most recently started run.
func (m *Manager) Latest(owner string) (*Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gcLocked()
	var latest *Run
	for _, r := range m.runs {
		if r.Owner == owner && (latest == nil || r.Stats.start.After(latest.Stats.start)) {
			latest = r
		}
	}
	if latest == nil {
		return nil, ErrNotFound
	}
	return latest, nil
}

// gcLocked drops runs that ended more than retention ago.
func (m *Manager) gcLocked() {
	now := time.Now()
	for id, r := range m.runs {
		if r.ended() {
			if r.endedAt.IsZero() {
				r.endedAt = now
			} else if now.Sub(r.endedAt) > retention {
				delete(m.runs, id)
			}
		}
	}
}

func (r *Run) ended() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
