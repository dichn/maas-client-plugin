package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dichn/maas-client-plugin/pkg/maas"
)

type fakeMaaS struct {
	token string
	subs  []maas.Subscription
	keys  []maas.APIKey
	err   error
}

func (f *fakeMaaS) ListSubscriptions(_ context.Context, token string) ([]maas.Subscription, error) {
	f.token = token
	return f.subs, f.err
}

func (f *fakeMaaS) SearchAPIKeys(_ context.Context, token string) ([]maas.APIKey, error) {
	f.token = token
	return f.keys, f.err
}

func (f *fakeMaaS) ListModels(_ context.Context, token string) ([]string, error) {
	f.token = token
	return []string{"m1"}, f.err
}

func do(h http.HandlerFunc, auth string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestSubscriptionsForwardsToken(t *testing.T) {
	f := &fakeMaaS{subs: []maas.Subscription{{Name: "s1"}}}
	h := &Handlers{MaaS: f}
	rec := do(h.Subscriptions, "Bearer abc")
	if rec.Code != http.StatusOK || f.token != "abc" {
		t.Fatalf("code=%d token=%q", rec.Code, f.token)
	}
	var got []maas.Subscription
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if len(got) != 1 || got[0].Name != "s1" {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestMissingToken(t *testing.T) {
	h := &Handlers{MaaS: &fakeMaaS{}}
	for _, auth := range []string{"", "Basic x", "Bearer "} {
		if rec := do(h.APIKeys, auth); rec.Code != http.StatusUnauthorized {
			t.Errorf("auth %q: code = %d", auth, rec.Code)
		}
	}
}

func TestUpstreamErrorMapping(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{&maas.UpstreamError{Status: http.StatusForbidden}, http.StatusForbidden},
		{&maas.UpstreamError{Status: http.StatusUnauthorized}, http.StatusUnauthorized},
		{&maas.UpstreamError{Status: http.StatusInternalServerError}, http.StatusBadGateway},
		{errors.New("dial tcp: refused"), http.StatusBadGateway},
	}
	for _, c := range cases {
		h := &Handlers{MaaS: &fakeMaaS{err: c.err}}
		if rec := do(h.APIKeys, "Bearer t"); rec.Code != c.want {
			t.Errorf("err %v: code = %d, want %d", c.err, rec.Code, c.want)
		}
	}
}
