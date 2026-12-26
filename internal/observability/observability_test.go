package observability

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLoggerFormatsAndLevels(t *testing.T) {
	var buf bytes.Buffer
	l := NewLogger(&buf, "warn", "json")
	l.Info("ignored info")
	l.Warn("visible warn", "job_id", "job-123")

	out := buf.String()
	if strings.Contains(out, "ignored info") {
		t.Fatalf("expected info log to be filtered at warn level, got %q", out)
	}
	if !strings.Contains(out, `"msg":"visible warn"`) || !strings.Contains(out, `"job_id":"job-123"`) {
		t.Fatalf("expected JSON warn log with structured field, got %q", out)
	}
	if ParseLevel("debug") != slog.LevelDebug || ParseLevel("error") != slog.LevelError {
		t.Fatal("ParseLevel did not map debug/error as expected")
	}
}

func TestMetricsPrometheusExposition(t *testing.T) {
	m := NewMetrics()
	m.IncJobSubmitted()
	m.IncJobOutcome("completed")
	m.IncTaskClaim()
	m.IncTaskCompletion(true)
	m.IncTaskRetry()
	m.AddLeaseExpirations(2)
	m.AddRecoveryEvents(1)
	m.IncDBError()
	m.SetWorkerCapacity(2, 8, 3)
	m.ObserveRPC("/nexus.v1.JobService/SubmitJob", "OK", 25*time.Millisecond)

	var buf bytes.Buffer
	m.WritePrometheus(&buf)
	out := buf.String()

	for _, want := range []string{
		"nexusgrid_jobs_submitted_total 1",
		`nexusgrid_jobs_completed_total{outcome="completed"} 1`,
		"nexusgrid_task_claims_total 1",
		`nexusgrid_task_completions_total{outcome="succeeded"} 1`,
		"nexusgrid_task_retries_total 1",
		"nexusgrid_lease_expirations_total 2",
		"nexusgrid_recovery_events_total 1",
		"nexusgrid_db_errors_total 1",
		"nexusgrid_active_workers 2",
		"nexusgrid_worker_slots_total 8",
		"nexusgrid_worker_slots_used 3",
		`nexusgrid_rpc_requests_total{method="/nexus.v1.JobService/SubmitJob",code="OK"} 1`,
		`nexusgrid_rpc_duration_seconds_count{method="/nexus.v1.JobService/SubmitJob"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing metric line %q in output:\n%s", want, out)
		}
	}
}

func TestOpsHandlerHealthReadyAndMetrics(t *testing.T) {
	ready := true
	m := NewMetrics()
	m.IncJobSubmitted()

	h := NewOpsHandler("controller", func(context.Context) error {
		if !ready {
			return errors.New("postgres://secret:pass@db:5432/nexusgrid unavailable")
		}
		return nil
	}, m)

	// /healthz always 200
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("/healthz unexpected response: %d %s", rec.Code, rec.Body.String())
	}

	// /readyz 200 when ready
	req = httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ready"`) {
		t.Fatalf("/readyz unexpected response: %d %s", rec.Code, rec.Body.String())
	}

	// /readyz 503 when not ready, and never leaks raw error/credentials
	ready = false
	req = httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz expected 503, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), "postgres://") {
		t.Fatalf("/readyz leaked sensitive error text: %s", rec.Body.String())
	}

	// /metrics returns Prometheus text
	req = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "nexusgrid_jobs_submitted_total 1") {
		t.Fatalf("/metrics unexpected response: %d %s", rec.Code, rec.Body.String())
	}
}
