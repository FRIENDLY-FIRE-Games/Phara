package auth

import (
	"context"
	"net/http"
	"runtime"
	"runtime/metrics"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Diagnostics are restricted to this API instance, its Go runtime and its own
// pool. No environment/host/connection details, paths, arbitrary remote
// probes or independently owned messenger database are queried.
type diagnosticProcess struct {
	State         string  `json:"state"`
	UptimeSeconds *uint64 `json:"uptimeSeconds,omitempty"`
	GoVersion     string  `json:"goVersion,omitempty"`
	Goroutines    *uint64 `json:"goroutines,omitempty"`
	HeapBytes     *uint64 `json:"heapBytes,omitempty"`
	RuntimeBytes  *uint64 `json:"runtimeBytes,omitempty"`
}
type diagnosticPool struct {
	Max                  int32   `json:"max"`
	Total                int32   `json:"total"`
	Acquired             int32   `json:"acquired"`
	Idle                 int32   `json:"idle"`
	Constructing         int32   `json:"constructing"`
	AcquireCount         *uint64 `json:"acquireCount,omitempty"`
	CanceledAcquireCount *uint64 `json:"canceledAcquireCount,omitempty"`
}
type diagnosticSnapshot struct {
	AsOf      time.Time         `json:"asOf"`
	Process   diagnosticProcess `json:"process"`
	Readiness string            `json:"readiness"`
	Pool      *diagnosticPool   `json:"pool,omitempty"`
}

// Configure once before registering handlers; cmd/phara passes the exact same
// trusted local schema readiness check as /readyz. No caller-supplied target.
func (s *Service) SetDiagnosticsReadiness(check func(context.Context) error) {
	s.diagnosticsReady = check
}
func diagnosticNumber(value uint64) *uint64 {
	if value > overviewMaxSafeInteger {
		return nil
	}
	return &value
}
func diagnosticCount(value int64) *uint64 {
	if value < 0 {
		return nil
	}
	return diagnosticNumber(uint64(value))
}
func diagnosticMetric(value metrics.Value) *uint64 {
	if value.Kind() != metrics.KindUint64 {
		return nil
	}
	return diagnosticNumber(value.Uint64())
}
func diagnosticPoolStats(stat *pgxpool.Stat) *diagnosticPool {
	if stat == nil {
		return nil
	}
	p := diagnosticPool{Max: stat.MaxConns(), Total: stat.TotalConns(), Acquired: stat.AcquiredConns(), Idle: stat.IdleConns(), Constructing: stat.ConstructingConns(), AcquireCount: diagnosticCount(stat.AcquireCount()), CanceledAcquireCount: diagnosticCount(stat.CanceledAcquireCount())}
	if p.Max <= 0 || p.Total < 0 || p.Total > p.Max || p.Acquired < 0 || p.Idle < 0 || p.Constructing < 0 || int64(p.Acquired)+int64(p.Idle)+int64(p.Constructing) != int64(p.Total) {
		return nil
	}
	return &p
}
func (s *Service) readDiagnostics(ctx context.Context) diagnosticSnapshot {
	data := diagnosticSnapshot{Process: diagnosticProcess{State: "responding"}, Readiness: "unknown"}
	if s.diagnosticsReady != nil {
		check, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
		err := s.diagnosticsReady(check)
		cancel()
		if err == nil {
			data.Readiness = "ready"
		} else {
			data.Readiness = "unavailable"
		}
	}
	if !s.startedAt.IsZero() {
		elapsed := time.Since(s.startedAt)
		if elapsed >= 0 {
			data.Process.UptimeSeconds = diagnosticNumber(uint64(elapsed / time.Second))
		}
	}
	version := runtime.Version()
	if len(version) <= 80 {
		safe := true
		for _, r := range version {
			if unicode.IsControl(r) {
				safe = false
				break
			}
		}
		if safe {
			data.Process.GoVersion = version
		}
	}
	samples := []metrics.Sample{{Name: "/sched/goroutines:goroutines"}, {Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/total:bytes"}}
	metrics.Read(samples)
	data.Process.Goroutines = diagnosticMetric(samples[0].Value)
	data.Process.HeapBytes = diagnosticMetric(samples[1].Value)
	data.Process.RuntimeBytes = diagnosticMetric(samples[2].Value)
	if s.db != nil {
		data.Pool = diagnosticPoolStats(s.db.Stat())
	}
	data.AsOf = time.Now().UTC()
	return data
}
func (s *Service) adminDiagnostics(w http.ResponseWriter, r *http.Request) {
	headers := r.Header.Values("X-Phara-Account")
	if len(headers) != 1 {
		invalidCredentials(w)
		return
	}
	bound, ok := auditPositiveID(headers[0])
	if !ok {
		invalidCredentials(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3500*time.Millisecond)
	defer cancel()
	r = r.WithContext(ctx)
	account, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	if account.ID != bound {
		invalidCredentials(w)
		return
	}
	if r.URL.RawQuery != "" {
		respond(w, http.StatusBadRequest, map[string]string{"error": "diagnostics-query"})
		return
	}
	if !s.diagnosticsLimiter.allow(account.ID, s.now()) || !s.diagnosticsMu.TryLock() {
		w.Header().Set("Retry-After", "1")
		limited(w)
		return
	}
	defer s.diagnosticsMu.Unlock()
	snapshot := s.readDiagnostics(ctx)
	current, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	if current.ID != account.ID {
		invalidCredentials(w)
		return
	}
	respond(w, http.StatusOK, snapshot)
}
