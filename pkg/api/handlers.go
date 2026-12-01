// Package api exposes the plugin's REST API. Requests arrive through the
// console's UserToken proxy, which forwards the logged-in user's token; it is
// passed through unchanged to the MaaS gateway, which authenticates it.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/dichn/maas-client-plugin/pkg/load"
	"github.com/dichn/maas-client-plugin/pkg/maas"
)

type MaaSClient interface {
	ListSubscriptions(ctx context.Context, token string) ([]maas.Subscription, error)
	SearchAPIKeys(ctx context.Context, token string) ([]maas.APIKey, error)
	ListModels(ctx context.Context, token string) ([]string, error)
}

type Handlers struct {
	MaaS MaaSClient
	// Load runs the rate-limit console's concurrent streams. Endpoints is
	// where they may be sent.
	Load      *load.Manager
	Endpoints Endpoints
}

func (h *Handlers) Subscriptions(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "missing_token")
		return
	}
	subs, err := h.MaaS.ListSubscriptions(r.Context(), token)
	if err != nil {
		upstreamError(w, "list subscriptions", err)
		return
	}
	jsonResponse(w, http.StatusOK, subs)
}

func (h *Handlers) APIKeys(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "missing_token")
		return
	}
	keys, err := h.MaaS.SearchAPIKeys(r.Context(), token)
	if err != nil {
		upstreamError(w, "search api keys", err)
		return
	}
	jsonResponse(w, http.StatusOK, keys)
}

type modelsRequest struct {
	APIKey string `json:"apiKey"`
}

// Models lists the MaaS models callable with the given API key (or, if none,
// the user's own token). POST so the key travels in the body: the console
// proxy replaces the Authorization header with the user's token.
func (h *Handlers) Models(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerToken(r)
	if !ok {
		jsonError(w, http.StatusUnauthorized, "missing_token")
		return
	}
	var req modelsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		jsonError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if k := strings.TrimSpace(req.APIKey); k != "" {
		token = k
	}
	models, err := h.MaaS.ListModels(r.Context(), token)
	if err != nil {
		upstreamError(w, "list models", err)
		return
	}
	jsonResponse(w, http.StatusOK, models)
}

func Health(w http.ResponseWriter, _ *http.Request) {
	jsonResponse(w, http.StatusOK, map[string]string{"status": "ok"})
}

func bearerToken(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, prefix) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(h, prefix))
	return token, token != ""
}

// upstreamError passes auth failures through and maps everything else to 502.
func upstreamError(w http.ResponseWriter, op string, err error) {
	var ue *maas.UpstreamError
	if errors.As(err, &ue) {
		slog.Warn("maas-api error", "op", op, "status", ue.Status, "body", ue.Body)
		switch ue.Status {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
			jsonError(w, ue.Status, http.StatusText(ue.Status))
		default:
			jsonError(w, http.StatusBadGateway, "maas_api_error")
		}
		return
	}
	slog.Error("maas-api request failed", "op", op, "error", err)
	jsonError(w, http.StatusBadGateway, "maas_api_unreachable")
}

func jsonResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func jsonError(w http.ResponseWriter, status int, msg string) {
	jsonResponse(w, status, map[string]string{"error": msg})
}
