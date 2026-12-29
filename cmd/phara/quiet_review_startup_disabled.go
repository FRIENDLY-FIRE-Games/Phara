//go:build !phara_quiet_hours_fixture

package main

import (
	"context"
	"net/http"
	"phara/internal/auth"
)

// No runtime flag or opt-in in ordinary builds. Even an environment value
// used by a synthetic tagged test cannot register any candidate endpoint.
func registerQuietReviewStartup(context.Context, *auth.Service, *http.ServeMux) error { return nil }
