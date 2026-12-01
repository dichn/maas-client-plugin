// Package maas is a minimal client for the RHOAI Models-as-a-Service API
// (maas-api), reached through the MaaS gateway so that the gateway's
// AuthPolicy resolves the caller's identity from their OpenShift token.
package maas

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const searchPageSize = 100

type TokenRateLimit struct {
	Limit  int64  `json:"limit"`
	Window string `json:"window"`
}

type ModelRef struct {
	Name            string           `json:"name"`
	ModelName       string           `json:"model_name"`
	Source          string           `json:"source"`
	TokenRateLimits []TokenRateLimit `json:"token_rate_limits"`
}

type Subscription struct {
	Name        string     `json:"subscription_id_header"`
	Description string     `json:"subscription_description"`
	Priority    int        `json:"priority"`
	ModelRefs   []ModelRef `json:"model_refs"`
}

type APIKey struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Username       string `json:"username"`
	Subscription   string `json:"subscription"`
	Tenant         string `json:"tenant"`
	CreationDate   string `json:"creationDate"`
	ExpirationDate string `json:"expirationDate"`
	Status         string `json:"status"`
	LastUsedAt     string `json:"lastUsedAt,omitempty"`
	Ephemeral      bool   `json:"ephemeral"`
}

type apiKeyPage struct {
	Data    []APIKey `json:"data"`
	HasMore bool     `json:"has_more"`
}

// UpstreamError carries a non-2xx response from maas-api.
type UpstreamError struct {
	Status int
	Body   string
}

func (e *UpstreamError) Error() string {
	return fmt.Sprintf("maas-api returned %d: %s", e.Status, e.Body)
}

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient builds a client for baseURL (e.g. https://maas.apps.example.com).
// caFile, if set, is a PEM bundle trusted in addition to the system roots.
func NewClient(baseURL, caFile string, insecureSkipVerify bool) (*Client, error) {
	transport, err := NewTransport(caFile, insecureSkipVerify, 0)
	if err != nil {
		return nil, err
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP:    &http.Client{Timeout: 15 * time.Second, Transport: transport},
	}, nil
}

// NewTransport returns a transport that trusts caFile (a PEM bundle, in
// addition to the system roots) for the MaaS gateway and other *.apps routes.
// maxConnsPerHost > 0 sizes the connection pool for that many parallel requests.
func NewTransport(caFile string, insecureSkipVerify bool, maxConnsPerHost int) (*http.Transport, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("read CA file: %w", err)
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no certificates found in %s", caFile)
		}
		tlsCfg.RootCAs = pool
	}
	if insecureSkipVerify {
		tlsCfg.InsecureSkipVerify = true //nolint:gosec // dev only, opt-in
	}
	t := &http.Transport{TLSClientConfig: tlsCfg, Proxy: http.ProxyFromEnvironment}
	if maxConnsPerHost > 0 {
		t.MaxConnsPerHost = maxConnsPerHost
		t.MaxIdleConnsPerHost = maxConnsPerHost
	}
	return t, nil
}

// ListSubscriptions returns the subscriptions visible to the token's user.
func (c *Client) ListSubscriptions(ctx context.Context, token string) ([]Subscription, error) {
	var subs []Subscription
	if err := c.do(ctx, http.MethodGet, "/maas-api/v1/subscriptions", token, nil, &subs); err != nil {
		return nil, err
	}
	if subs == nil {
		subs = []Subscription{}
	}
	return subs, nil
}

// SearchAPIKeys returns all API keys owned by the token's user, following pagination.
func (c *Client) SearchAPIKeys(ctx context.Context, token string) ([]APIKey, error) {
	keys := []APIKey{}
	for offset := 0; ; offset += searchPageSize {
		body := map[string]any{"pagination": map[string]int{"limit": searchPageSize, "offset": offset}}
		var page apiKeyPage
		if err := c.do(ctx, http.MethodPost, "/maas-api/v1/api-keys/search", token, body, &page); err != nil {
			return nil, err
		}
		keys = append(keys, page.Data...)
		if !page.HasMore || len(page.Data) == 0 {
			return keys, nil
		}
	}
}

// ListModels returns the ids of the models the token (an API key or an
// OpenShift token) can call, from the OpenAI-compatible GET /v1/models.
func (c *Client) ListModels(ctx context.Context, token string) ([]string, error) {
	var resp struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/models", token, nil, &resp); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(resp.Data))
	for _, m := range resp.Data {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

func (c *Client) do(ctx context.Context, method, path, token string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return &UpstreamError{Status: resp.StatusCode, Body: msg}
	}
	return json.Unmarshal(data, out)
}
