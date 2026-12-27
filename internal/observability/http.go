package observability

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"time"
)

// NewOpsHandler builds an HTTP handler for /healthz, /readyz, and optional /metrics.
// Responses never include sensitive configuration, credentials, or raw database URLs.
func NewOpsHandler(component string, readyFn func(context.Context) error, metrics *Metrics) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeHealthJSON(w, http.StatusOK, map[string]string{
			"status":    "ok",
			"component": component,
		})
	})

	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if readyFn != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := readyFn(ctx); err != nil {
				writeHealthJSON(w, http.StatusServiceUnavailable, map[string]string{
					"status":    "not_ready",
					"component": component,
				})
				return
			}
		}
		writeHealthJSON(w, http.StatusOK, map[string]string{
			"status":    "ready",
			"component": component,
		})
	})

	if metrics != nil {
		mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			metrics.WritePrometheus(w)
		})
	}

	return mux
}

// StartOpsServer binds addr and starts serving the operational HTTP endpoints in a background goroutine.
func StartOpsServer(addr string, handler http.Handler) (*http.Server, net.Listener, error) {
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, nil, err
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	go func() {
		_ = srv.Serve(lis)
	}()
	return srv, lis, nil
}

func writeHealthJSON(w http.ResponseWriter, status int, payload map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
