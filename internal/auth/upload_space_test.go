package auth

import (
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadSpaceReserveAndConcurrentBudget(t *testing.T) {
	reserve := uint64(DefaultUploadDiskReserveBytes)
	limit := int64(25 << 20)
	want := reserve + 8*uint64(limit) + 8*uint64(maxDocumentImageBytes+1)
	required, ok := requiredUploadSpace(reserve, limit)
	if !ok || required != want {
		t.Fatalf("required=%d ok=%v want=%d", required, ok, want)
	}
	if hasUploadSpace(want-1, reserve, limit) || !hasUploadSpace(want, reserve, limit) {
		t.Fatal("incorrect reserve boundary")
	}
	docsOnly := reserve + 8*uint64(maxDocumentImageBytes+1)
	if hasUploadSpace(docsOnly-1, reserve, 0) || !hasUploadSpace(docsOnly, reserve, 0) {
		t.Fatal("documents-only budget")
	}
	for _, v := range []struct {
		reserve uint64
		limit   int64
	}{
		{0, limit}, {reserve - 1, limit}, {uint64(MaxUploadDiskReserveBytes) + 1, limit},
		{reserve, -1}, {reserve, math.MaxInt64},
	} {
		if _, ok := requiredUploadSpace(v.reserve, v.limit); ok || hasUploadSpace(math.MaxUint64, v.reserve, v.limit) {
			t.Fatal("invalid or overflowing budget accepted")
		}
	}
}

func TestUploadSpaceBlockOverflowAndConfig(t *testing.T) {
	if got, ok := availableBlockBytes(123, 4096); !ok || got != 123*4096 {
		t.Fatal("wrong block capacity")
	}
	if _, ok := availableBlockBytes(math.MaxUint64, 2); ok {
		t.Fatal("overflow accepted")
	}
	if _, ok := availableBlockBytes(100, 0); ok {
		t.Fatal("unknown block size accepted")
	}
	if got, ok := availableBlockBytes(0, 4096); !ok || got != 0 {
		t.Fatal("empty disk misread")
	}
	s := &Service{}
	for _, v := range []int64{-1, 0, DefaultUploadDiskReserveBytes - 1, MaxUploadDiskReserveBytes + 1} {
		if s.SetUploadDiskReserve(v) == nil {
			t.Fatalf("invalid reserve %d accepted", v)
		}
	}
	if err := s.SetUploadDiskReserve(2 << 30); err != nil || s.uploadDiskReserve != 2<<30 {
		t.Fatal("valid reserve refused")
	}
	if s.SetUploadDiskReserve(0) == nil || s.uploadDiskReserve != 2<<30 {
		t.Fatal("invalid change disabled reserve")
	}
}

func TestUploadSpaceUnknownVolumeReturns507(t *testing.T) {
	s := &Service{}
	for _, dir := range []string{"", filepath.Join(t.TempDir(), "not-created")} {
		w := httptest.NewRecorder()
		if s.allowDiskUpload(w, dir, 25<<20) || w.Code != http.StatusInsufficientStorage || !strings.Contains(w.Body.String(), "upload-storage-unavailable") {
			t.Fatalf("unexpected unknown-volume response %d", w.Code)
		}
	}
	w := httptest.NewRecorder()
	if respondUploadDiskFull(w, errors.New("unrelated")) {
		t.Fatal("unrelated errors must retain existing handling")
	}
}
