package main

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gorilla/mux"

	"github.com/dichn/maas-client-plugin/pkg/api"
	"github.com/dichn/maas-client-plugin/pkg/load"
	"github.com/dichn/maas-client-plugin/pkg/maas"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	maasURL := os.Getenv("MAAS_URL")
	if maasURL == "" {
		slog.Error("MAAS_URL is required (e.g. https://maas.apps.<cluster-domain>)")
		os.Exit(1)
	}
	insecure := os.Getenv("MAAS_INSECURE_SKIP_VERIFY") == "true"
	if insecure {
		slog.Warn("MAAS_INSECURE_SKIP_VERIFY enabled — TLS verification to MaaS is disabled")
	}
	client, err := maas.NewClient(maasURL, os.Getenv("MAAS_CA_FILE"), insecure)
	if err != nil {
		slog.Error("failed to create MaaS client", "error", err)
		os.Exit(1)
	}

	// Rate-limit console: concurrent streams to MaaS or NeMo Guardrails.
	maxStreams := envInt("MAX_STREAMS", 100)
	maxTotalStreams := envInt("MAX_TOTAL_STREAMS", 2*maxStreams)
	maxDuration := envDuration("MAX_DURATION", 10*time.Minute)
	transport, err := maas.NewTransport(os.Getenv("MAAS_CA_FILE"), insecure, 0)
	if err != nil {
		slog.Error("failed to create load transport", "error", err)
		os.Exit(1)
	}
	loadManager := load.NewManager(transport, maxStreams, maxTotalStreams, maxDuration)

	h := &api.Handlers{
		MaaS:      client,
		Load:      loadManager,
		Endpoints: api.Endpoints{MaaSURL: maasURL, NeMoURL: os.Getenv("NEMO_URL")},
	}

	r := mux.NewRouter()
	apiRouter := r.PathPrefix("/api").Subrouter()
	apiRouter.HandleFunc("/health", api.Health).Methods("GET")
	apiRouter.HandleFunc("/subscriptions", h.Subscriptions).Methods("GET")
	apiRouter.HandleFunc("/api-keys", h.APIKeys).Methods("GET")
	apiRouter.HandleFunc("/models", h.Models).Methods("POST")
	apiRouter.HandleFunc("/targets", h.Targets).Methods("GET")
	apiRouter.HandleFunc("/runs", h.StartRun).Methods("POST")
	apiRouter.HandleFunc("/runs/{id}", h.GetRun).Methods("GET")
	apiRouter.HandleFunc("/runs/{id}", h.StopRun).Methods("DELETE")

	// Serve console plugin static files
	pluginDir := os.Getenv("PLUGIN_DIST_DIR")
	if pluginDir == "" {
		pluginDir = "dist"
	}
	r.HandleFunc("/plugin-manifest.json", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(pluginDir, "plugin-manifest.json"))
	})
	r.PathPrefix("/").Handler(http.FileServer(http.Dir(pluginDir)))

	port := os.Getenv("PORT")
	if port == "" {
		port = "9443"
	}
	certFile := os.Getenv("TLS_CERT_FILE")
	keyFile := os.Getenv("TLS_KEY_FILE")
	slog.Info("starting server", "port", port, "maasURL", maasURL, "nemoURL", os.Getenv("NEMO_URL"),
		"maxStreams", maxStreams, "maxTotalStreams", maxTotalStreams, "maxDuration", maxDuration)

	if certFile != "" && keyFile != "" {
		err = http.ListenAndServeTLS(":"+port, certFile, keyFile, r)
	} else if os.Getenv("DEV_MODE") == "true" {
		slog.Warn("TLS disabled — running plain HTTP (dev mode only)")
		err = http.ListenAndServe(":"+port, r)
	} else {
		slog.Error("TLS_CERT_FILE and TLS_KEY_FILE are required in production (set DEV_MODE=true to bypass)")
		os.Exit(1)
	}
	if err != nil {
		slog.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

func envDuration(name string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}
