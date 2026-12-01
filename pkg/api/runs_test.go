package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dichn/maas-client-plugin/pkg/load"
)

func testHandlers() *Handlers {
	return &Handlers{
		Load:      load.NewManager(http.DefaultTransport.(*http.Transport), 10, 100, time.Minute),
		Endpoints: Endpoints{MaaSURL: "https://maas.apps.example.com/", NeMoURL: "https://nemo.apps.example.com"},
	}
}

func TestNeMoBaseURL(t *testing.T) {
	e := testHandlers().Endpoints
	cases := map[string]string{
		"":                                    "https://nemo.apps.example.com/v1",
		"https://other.apps.example.com/":     "https://other.apps.example.com/v1",
		"https://other.apps.example.com/v1":   "https://other.apps.example.com/v1",
		"https://other.apps.example.com/x?q=": "https://other.apps.example.com/x/v1",
	}
	for in, want := range cases {
		got, err := e.NeMoBaseURL(in)
		if err != nil || got != want {
			t.Errorf("NeMoBaseURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"http://nemo.apps.example.com", "https://evil.com", "https://apps.example.com.evil.com", "https://169.254.169.254"} {
		if _, err := e.NeMoBaseURL(bad); err == nil {
			t.Errorf("NeMoBaseURL(%q) accepted", bad)
		}
	}
}

func TestConfigResolvesCredentials(t *testing.T) {
	h := testHandlers()
	base := startRunRequest{Model: "m", Prompt: "p", MaxTokens: 10, Streams: 2, DurationSec: 30}

	maas := base
	maas.Target = load.TargetMaaS
	maas.APIKey = " sk-123 "
	cfg, err := h.config(maas, "user-token")
	if err != nil || cfg.Token != "sk-123" || cfg.BaseURL != "https://maas.apps.example.com/v1" {
		t.Fatalf("maas cfg = %+v, %v", cfg, err)
	}
	maas.APIKey = ""
	if cfg, _ := h.config(maas, "user-token"); cfg.Token != "user-token" {
		t.Fatalf("maas without key token = %q", cfg.Token)
	}

	nemo := base
	nemo.Target = load.TargetNeMo
	nemo.APIKey = "ignored"
	cfg, err = h.config(nemo, "user-token")
	if err != nil || cfg.Token != "user-token" || cfg.BaseURL != "https://nemo.apps.example.com/v1" {
		t.Fatalf("nemo cfg = %+v, %v", cfg, err)
	}
}

func TestConfigValidates(t *testing.T) {
	h := testHandlers()
	ok := startRunRequest{Target: load.TargetMaaS, Model: "m", Prompt: "p", MaxTokens: 10, Streams: 2, DurationSec: 30}
	bad := map[string]func(*startRunRequest){
		"target":   func(r *startRunRequest) { r.Target = "x" },
		"model":    func(r *startRunRequest) { r.Model = " " },
		"prompt":   func(r *startRunRequest) { r.Prompt = "" },
		"streams":  func(r *startRunRequest) { r.Streams = 11 },
		"duration": func(r *startRunRequest) { r.DurationSec = 61 },
		"tokens":   func(r *startRunRequest) { r.MaxTokens = 0 },
		"long":     func(r *startRunRequest) { r.Prompt = strings.Repeat("a", maxPromptLen+1) },
	}
	for name, mutate := range bad {
		req := ok
		mutate(&req)
		if _, err := h.config(req, "t"); err == nil {
			t.Errorf("%s: accepted %+v", name, req)
		}
	}
	if _, err := h.config(ok, "t"); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
}
