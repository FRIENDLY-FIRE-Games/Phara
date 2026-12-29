//go:build phara_quiet_hours_fixture

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"phara/internal/auth"
)

// Synthetic tagged binary only; ordinary production builds have no reader of
// this variable, registration method or candidate activity endpoint.
func registerQuietReviewStartup(ctx context.Context, s *auth.Service, mux *http.ServeMux) error {
	switch os.Getenv("PHARA_TEST_QUIET_STARTUP") {
	case "", "0":
		return nil
	case "1":
		if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("PHARA_LOCAL_SYNTHETIC") != "1" || os.Getenv("PHARA_OPENAI_API_KEY") != "" || os.Getenv("PHARA_AGENT_PREVIEW") == "1" || os.Getenv("PHARA_SMTP_ADDRESS") != "" || os.Getenv("PHARA_TASKS_ENABLED") != "0" {
			return errors.New("not isolated quiet startup fixture")
		}
		return s.RegisterQuietStartupFixture(ctx, mux, envOr("PHARA_ADDR", "127.0.0.1:8080"))
	default:
		return errors.New("invalid synthetic quiet startup opt-in")
	}
}
