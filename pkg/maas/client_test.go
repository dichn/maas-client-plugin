package maas

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListSubscriptionsForwardsToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/maas-api/v1/subscriptions" || r.Method != http.MethodGet {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		_, _ = w.Write([]byte(`[{"subscription_id_header":"s1","priority":10,"model_refs":[{"name":"m","token_rate_limits":[{"limit":1000,"window":"1m"}]}]}]`))
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL+"/", "", false)
	subs, err := c.ListSubscriptions(context.Background(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 1 || subs[0].Name != "s1" || subs[0].Priority != 10 || subs[0].ModelRefs[0].TokenRateLimits[0].Limit != 1000 {
		t.Fatalf("unexpected subs: %+v", subs)
	}
}

func TestListSubscriptionsNullIsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`null`))
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, "", false)
	subs, err := c.ListSubscriptions(context.Background(), "tok")
	if err != nil || subs == nil || len(subs) != 0 {
		t.Fatalf("subs=%v err=%v", subs, err)
	}
}

func TestSearchAPIKeysPaginates(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/maas-api/v1/api-keys/search" || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			Pagination struct{ Limit, Offset int } `json:"pagination"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Pagination.Offset != calls*searchPageSize || body.Pagination.Limit != searchPageSize {
			t.Errorf("call %d: pagination = %+v", calls, body.Pagination)
		}
		calls++
		if calls == 1 {
			_, _ = w.Write([]byte(`{"data":[{"id":"a","name":"k1","subscription":"s1","status":"active"}],"has_more":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"b","name":"k2","subscription":"s1","status":"revoked"}],"has_more":false}`))
	}))
	defer srv.Close()

	c, _ := NewClient(srv.URL, "", false)
	keys, err := c.SearchAPIKeys(context.Background(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(keys) != 2 || keys[1].Name != "k2" || keys[1].Status != "revoked" {
		t.Fatalf("calls=%d keys=%+v", calls, keys)
	}
}

func TestUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer srv.Close()
	c, _ := NewClient(srv.URL, "", false)
	_, err := c.ListSubscriptions(context.Background(), "tok")
	var ue *UpstreamError
	if !errors.As(err, &ue) || ue.Status != http.StatusUnauthorized {
		t.Fatalf("err = %v", err)
	}
}

func TestNewClientBadCAFile(t *testing.T) {
	if _, err := NewClient("https://x", "/nonexistent/ca.crt", false); err == nil {
		t.Fatal("expected error for missing CA file")
	}
}
