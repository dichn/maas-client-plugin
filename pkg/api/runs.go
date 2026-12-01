package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/dichn/maas-client-plugin/pkg/load"
)

const (
	maxPromptLen = 20000
	maxMaxTokens = 8192
)

// Endpoints are the inference endpoints the rate-limit console may call.
type Endpoints struct {
	MaaSURL string // MaaS gateway base URL, e.g. https://maas.apps.example.com
	NeMoURL string // optional default NeMo Guardrails route, e.g. https://nemo.apps.example.com
}

// AppsDomain is the cluster's apps domain, derived from the MaaS gateway host
// (maas.apps.example.com -> apps.example.com). NeMo URLs must be under it.
func (e Endpoints) AppsDomain() string {
	u, err := url.Parse(e.MaaSURL)
	if err != nil {
		return ""
	}
	host := u.Hostname()
	if i := strings.IndexByte(host, '.'); i > 0 {
		return host[i+1:]
	}
	return ""
}

// NeMoBaseURL validates a user-supplied NeMo URL (or the default) and returns
// its OpenAI base URL ending in /v1. Only https routes under the cluster apps
// domain are allowed, so the backend can't be used to reach arbitrary hosts.
func (e Endpoints) NeMoBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = e.NeMoURL
	}
	if raw == "" {
		return "", errors.New("NeMo Guardrails URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("NeMo Guardrails URL must be an https URL")
	}
	domain := e.AppsDomain()
	if domain == "" || !strings.HasSuffix(u.Hostname(), "."+domain) {
		return "", fmt.Errorf("NeMo Guardrails URL must be a route under *.%s", domain)
	}
	base := strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/")
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	return base, nil
}

type targetsResponse struct {
	MaaSURL        string `json:"maasUrl"`
	NeMoURL        string `json:"nemoUrl"`
	AppsDomain     string `json:"appsDomain"`
	MaxStreams     int    `json:"maxStreams"`
	MaxDurationSec int    `json:"maxDurationSec"`
}

// Targets returns the endpoints and limits the console form needs.
func (h *Handlers) Targets(w http.ResponseWriter, _ *http.Request) {
	jsonResponse(w, http.StatusOK, targetsResponse{
		MaaSURL:        strings.TrimRight(h.Endpoints.MaaSURL, "/") + "/v1",
		NeMoURL:        h.Endpoints.NeMoURL,
		AppsDomain:     h.Endpoints.AppsDomain(),
		MaxStreams:     h.Load.MaxStreams,
		MaxDurationSec: int(h.Load.MaxDuration / time.Second),
	})
}

type startRunRequest struct {
	Target      load.Target `json:"target"`
	URL         string      `json:"url"`
	APIKey      string      `json:"apiKey"`
	Model       string      `json:"model"`
	Prompt      string      `json:"prompt"`
	MaxTokens   int         `json:"maxTokens"`
	Streams     int         `json:"streams"`
	DurationSec int         `json:"durationSec"`
}

// config validates the request and resolves the upstream URL and credential.
func (h *Handlers) config(req startRunRequest, userToken string) (load.Config, error) {
	cfg := load.Config{
		Target:    req.Target,
		Model:     strings.TrimSpace(req.Model),
		Prompt:    req.Prompt,
		MaxTokens: req.MaxTokens,
		Streams:   req.Streams,
		Duration:  time.Duration(req.DurationSec) * time.Second,
	}
	switch req.Target {
	case load.TargetMaaS:
		cfg.BaseURL = strings.TrimRight(h.Endpoints.MaaSURL, "/") + "/v1"
		// A MaaS API key, or the user's own token if none is given.
		cfg.Token = strings.TrimSpace(req.APIKey)
		if cfg.Token == "" {
			cfg.Token = userToken
		}
	case load.TargetNeMo:
		base, err := h.Endpoints.NeMoBaseURL(req.URL)
		if err != nil {
			return cfg, err
		}
		cfg.BaseURL = base
		cfg.Token = userToken // NeMo authenticates OpenShift users; it holds its own MaaS key
	default:
		return cfg, errors.New(`target must be "maas" or "nemo"`)
	}
	switch {
	case cfg.Model == "":
		return cfg, errors.New("model is required")
	case strings.TrimSpace(cfg.Prompt) == "":
		return cfg, errors.New("prompt is required")
	case len(cfg.Prompt) > maxPromptLen:
		return cfg, fmt.Errorf("prompt is longer than %d characters", maxPromptLen)
	case cfg.MaxTokens < 1 || cfg.MaxTokens > maxMaxTokens:
		return cfg, fmt.Errorf("maxTokens must be between 1 and %d", maxMaxTokens)
	case cfg.Streams < 1 || cfg.Streams > h.Load.MaxStreams:
		return cfg, fmt.Errorf("streams must be between 1 and %d", h.Load.MaxStreams)
	case cfg.Duration < time.Second || cfg.Duration > h.Load.MaxDuration:
		return cfg, fmt.Errorf("durationSec must be between 1 and %d", int(h.Load.MaxDuration/time.Second))
	}
	return cfg, nil
}

func (h *Handlers) StartRun(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "missing_token")
		return
	}
	var req startRunRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	cfg, err := h.config(req, token)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	run, err := h.Load.Start(load.Owner(token), cfg)
	if errors.Is(err, load.ErrBusy) {
		jsonError(w, http.StatusConflict, err.Error())
		return
	} else if errors.Is(err, load.ErrCapacity) {
		jsonError(w, http.StatusServiceUnavailable, err.Error())
		return
	} else if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	jsonResponse(w, http.StatusCreated, run.Snapshot())
}

// GetRun returns a run's snapshot; the id "current" means the user's latest run.
func (h *Handlers) GetRun(w http.ResponseWriter, r *http.Request) {
	h.withRun(w, r, func(run *load.Run) { jsonResponse(w, http.StatusOK, run.Snapshot()) })
}

func (h *Handlers) StopRun(w http.ResponseWriter, r *http.Request) {
	h.withRun(w, r, func(run *load.Run) {
		run.Stop()
		jsonResponse(w, http.StatusOK, run.Snapshot())
	})
}

func (h *Handlers) withRun(w http.ResponseWriter, r *http.Request, fn func(*load.Run)) {
	token, ok := bearerToken(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "missing_token")
		return
	}
	var run *load.Run
	var err error
	if id := mux.Vars(r)["id"]; id == "current" {
		run, err = h.Load.Latest(load.Owner(token))
	} else {
		run, err = h.Load.Get(load.Owner(token), id)
	}
	if err != nil {
		jsonError(w, http.StatusNotFound, err.Error())
		return
	}
	fn(run)
}
