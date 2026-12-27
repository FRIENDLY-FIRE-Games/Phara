package auth

import (
	"context"
	"errors"
	"runtime"
	"runtime/metrics"
	"testing"
	"time"
)

func TestDiagnosticsRuntimeSnapshot(t *testing.T) {
	s := &Service{startedAt: time.Now().Add(-65 * time.Second)}
	snapshot := s.readDiagnostics(t.Context())
	if snapshot.Process.State != "responding" || snapshot.Process.UptimeSeconds == nil || *snapshot.Process.UptimeSeconds < 65 || snapshot.Process.GoVersion != runtime.Version() || snapshot.Process.Goroutines == nil || *snapshot.Process.Goroutines < 1 || snapshot.Process.HeapBytes == nil || snapshot.Process.RuntimeBytes == nil || snapshot.Readiness != "unknown" || snapshot.Pool != nil {
		t.Fatalf("unexpected runtime snapshot %+v", snapshot)
	}
	s.SetDiagnosticsReadiness(func(ctx context.Context) error {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 1200*time.Millisecond {
			t.Error("readiness missing bound")
		}
		return nil
	})
	snapshot = s.readDiagnostics(t.Context())
	if snapshot.Readiness != "ready" {
		t.Fatal("trusted readiness callback not reflected")
	}
	s.SetDiagnosticsReadiness(func(context.Context) error { return errors.New("synthetic diagnostic detail") })
	snapshot = s.readDiagnostics(t.Context())
	if snapshot.Readiness != "unavailable" {
		t.Fatal("failed readiness not reflected")
	}
	if diagnosticCount(-1) != nil || diagnosticNumber(overviewMaxSafeInteger+1) != nil || diagnosticMetric(metrics.Value{}) != nil || diagnosticPoolStats(nil) != nil {
		t.Fatal("unsupported value presented as metric")
	}
}
