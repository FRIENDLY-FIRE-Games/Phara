package main

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"phara/internal/auth"
	"phara/internal/platform"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string) error {
	db, err := platform.OpenDB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	var scope string
	var schema int
	if err = db.QueryRow(ctx, `SELECT server_scope::text,(SELECT max(version) FROM phara_schema_migrations) FROM phara_platform_config WHERE singleton`).Scan(&scope, &schema); err != nil || schema < 65 {
		return errors.New("platform requires workspace identity schema >=65")
	}
	if len(args) == 1 && args[0] == "scope" {
		fmt.Println(scope)
		return nil
	}
	expected, err := platform.ScopeEnv()
	if err != nil || expected != scope {
		return errors.New("platform server scope mismatch")
	}
	if len(args) == 1 && args[0] == "disable-capture" {
		_, err = db.Exec(ctx, `UPDATE phara_platform_config SET capture_enabled=false WHERE singleton`)
		return err
	}
	if len(args) == 2 && args[0] == "replay" {
		replayed, err := (platform.Outbox{DB: db}).Replay(ctx, args[1])
		if err != nil {
			return err
		}
		if !replayed {
			return errors.New("dead-letter event not found")
		}
		return nil
	}
	if len(args) != 1 || args[0] != "serve" {
		return errors.New("usage: phara-platform scope | serve | disable-capture | replay <event-id>")
	}
	signer, err := platform.SigningKey()
	if err != nil {
		return err
	}
	gateway, err := platform.SecretEnv("PHARA_GATEWAY_KEY")
	if err != nil {
		return err
	}
	service, err := platform.SecretEnv("PHARA_PLATFORM_SERVICE_KEY")
	if err != nil {
		return err
	}
	webhook, err := platform.SecretEnv("PHARA_IDENTITY_WEBHOOK_KEY")
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(gateway, webhook) == 1 || subtle.ConstantTimeCompare(service, webhook) == 1 || subtle.ConstantTimeCompare(signer.Key.Seed(), gateway) == 1 || subtle.ConstantTimeCompare(signer.Key.Seed(), service) == 1 || subtle.ConstantTimeCompare(signer.Key.Seed(), webhook) == 1 {
		return errors.New("platform secrets must be distinct")
	}
	reader, err := auth.NewPlatformReader(db, os.Getenv("PHARA_BASE_URL"))
	if err != nil {
		return err
	}
	messengerOrigin := platform.Env("PHARA_MESSENGER_INTERNAL_ORIGIN", "http://messenger:8080")
	keys := map[string]ed25519.PublicKey{signer.KeyID: signer.Key.Public().(ed25519.PublicKey)}
	limits := map[string]time.Time{}
	previousID, previous, until, err := platform.PreviousKey("PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY", signer.KeyID, time.Now())
	if err != nil {
		return err
	}
	if previousID != "" {
		if subtle.ConstantTimeCompare(previous, signer.Key.Public().(ed25519.PublicKey)) == 1 {
			return errors.New("previous public key must differ from current")
		}
		keys[previousID] = ed25519.PublicKey(previous)
		limits[previousID] = until
	}

	facade, err := auth.NewPlatformFacade(reader, auth.PlatformConfig{Scope: scope, Signer: signer, Keys: keys, KeyNotAfter: limits, GatewayKey: gateway, ServiceKey: service, WorkspaceOrigin: platform.Env("PHARA_WORKSPACE_INTERNAL_ORIGIN", "http://app:8080"), MessengerOrigin: messengerOrigin})
	if err != nil {
		return err
	}
	sender, err := platform.NewSender(platform.Outbox{DB: db}, messengerOrigin, scope, platform.WebhookKey{ID: os.Getenv("PHARA_IDENTITY_WEBHOOK_KEY_ID"), Secret: webhook})
	if err != nil {
		return err
	}
	// Only the explicitly started optional platform service enables capture;
	// preserve the enabled bit across outages so changes remain durable.
	if _, err = db.Exec(ctx, `UPDATE phara_platform_config SET capture_enabled=true WHERE singleton`); err != nil {
		return err
	}
	go sender.Run(ctx)
	mux := http.NewServeMux()
	facade.Register(mux)
	return platform.Serve(ctx, platform.Env("PHARA_PLATFORM_ADDR", "127.0.0.1:8080"), mux)
}
