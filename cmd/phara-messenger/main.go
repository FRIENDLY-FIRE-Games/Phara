package main

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"phara/internal/messenger"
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
// A startup or HTTP failure can return while the message hub holds a LISTEN
// connection. Cancel run-owned workers before closing their pool; the parent
// context belongs to main and may remain live until run returns.
func messengerRunLifetime(parent context.Context, closePool func()) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	return ctx, func() {
		defer closePool()
		cancel()
	}
}
func run(ctx context.Context, args []string) error {
	// Fixed local metadata command: no configuration, database, network or
	// secret environment is needed. It accepts no path or other parameters.
	if len(args) == 1 && args[0] == "attachment-space-probe" {
		device, available, ok := messenger.AttachmentSpaceMetadata()
		if !ok {
			return errors.New("attachment space metadata unavailable")
		}
		_, err := fmt.Fprintf(os.Stdout, "%d %d\n", device, available)
		return err
	}
	if len(args)==1&&args[0]=="voice-off-stage-probe"{return runVoiceOffStageProbe(ctx)}
	if len(args) != 1 || (args[0] != "migrate" && args[0] != "serve" && args[0] != "voice-direct-membership" && args[0] != "quiet-virgin-seed-provision") {
		return errors.New("usage: phara-messenger migrate | serve | attachment-space-probe | voice-off-stage-probe | voice-direct-membership | quiet-virgin-seed-provision")
	}
	if args[0]=="serve" {if err:=messenger.ChannelMentionReviewStartupGuard(os.Getenv("PHARA_CHANNEL_MENTIONS_ENABLED"));err!=nil{return err}}
	scope, err := platform.ScopeEnv()
	if err != nil {
		return err
	}
	db, err := platform.OpenDB(ctx)
	if err != nil {
		return err
	}
	ctx, closeRun := messengerRunLifetime(ctx, db.Close)
	defer closeRun()
	store := messenger.Store{DB: db, Scope: scope}
	if args[0]=="quiet-virgin-seed-provision"{return provisionWriterQuietSeed(ctx,store)}
	if args[0]=="voice-direct-membership"{if err=store.Ready(ctx);err!=nil{return err};return voiceDirectMembership(ctx,store)}
	if args[0] == "migrate" {
		return store.Migrate(ctx)
	}
	if err = store.Ready(ctx); err != nil {
		return errors.New("messenger schema not ready or scope mismatch")
	}
	signingID := os.Getenv("PHARA_PLATFORM_SIGNING_KEY_ID")
	if !platform.ValidKeyID(signingID) {
		return platform.ErrUnauthorized
	}
	public, err := platform.SecretEnv("PHARA_PLATFORM_PUBLIC_KEY")
	if err != nil {
		return err
	}
	webhook, err := platform.SecretEnv("PHARA_IDENTITY_WEBHOOK_KEY")
	if err != nil {
		return err
	}
	webhookID := os.Getenv("PHARA_IDENTITY_WEBHOOK_KEY_ID")
	if !platform.ValidKeyID(webhookID) {
		return platform.ErrEvent
	}
	secret, err := platform.SecretEnv("PHARA_PLATFORM_SERVICE_KEY")
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(secret, webhook) == 1 {
		return errors.New("platform secrets must be distinct")
	}
	identity, err := messenger.NewRemoteIdentity(platform.Env("PHARA_PLATFORM_INTERNAL_ORIGIN", "http://platform:8080"), secret)
	if err != nil {
		return err
	}
	ticketKeys := map[string]ed25519.PublicKey{signingID: public}
	ticketLimits := map[string]time.Time{}
	previousID, previous, until, err := platform.PreviousKey("PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY", signingID, time.Now())
	if err != nil {
		return err
	}
	if previousID != "" {
		if subtle.ConstantTimeCompare(previous, public) == 1 {
			return errors.New("previous public key must differ from current")
		}
		ticketKeys[previousID] = ed25519.PublicKey(previous)
		ticketLimits[previousID] = until
	}
	webhookKeys := map[string][]byte{webhookID: webhook}
	webhookLimits := map[string]time.Time{}
	previousID, previous, until, err = platform.PreviousKey("PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY", webhookID, time.Now())
	if err != nil {
		return err
	}
	if previousID != "" {
		if subtle.ConstantTimeCompare(previous, secret) == 1 || subtle.ConstantTimeCompare(previous, webhook) == 1 {
			return errors.New("platform secrets must be distinct")
		}
		webhookKeys[previousID] = previous
		webhookLimits[previousID] = until
	}
	go store.RunReconcile(ctx, identity)
	publicOrigin, err := platform.PublicOrigin(os.Getenv("PHARA_BASE_URL"))
	if err != nil {
		return err
	}
	hub := messenger.NewMessageHub()
	go hub.Run(ctx, db)
	server := messenger.Server{Store: store, Identity: identity, Hub: hub, ReceiptKey: messenger.ReceiptKey(secret), PublicOrigin: publicOrigin, Tickets: platform.Verifier{Scope: scope, Audience: "messenger", Keys: ticketKeys, KeyNotAfter: ticketLimits}, Webhooks: platform.WebhookVerifier{Scope: scope, Keys: webhookKeys, KeyNotAfter: webhookLimits}}
	if err:=configureOrdinaryPresenceDirect(ctx,&server);err!=nil{return err}
	stopVirginEpoch,e:=startOrdinaryVirginEpochWriter(ctx,&server);if e!=nil{return e};defer stopVirginEpoch()
	stopFenceWriter,e:=startOrdinaryQuietFenceWriter(ctx,&server);if e!=nil{return e};defer stopFenceWriter()
	stopMention,e:=startOrdinaryMentionRuntime(ctx,&server);if e!=nil{return e};defer stopMention()
	stopMentionSource,e:=startOrdinaryMentionSource(ctx,&server);if e!=nil{return e};defer stopMentionSource()
	if err := server.ConfigureOrdinaryChannelInfo(ctx, secret, os.Getenv("PHARA_MESSENGER_CHANNEL_INFO_ENABLED")); err != nil { return err }
	if err := server.ConfigureOrdinaryDiscussions(ctx, os.Getenv("PHARA_MESSENGER_DISCUSSIONS_ENABLED")); err != nil { return err }
	// Uploads are opt-in only after verified independent DB/probe volume disk
	// topology and a fresh schema-9 recovery point. Reads remain available.
	if os.Getenv("PHARA_MESSENGER_ATTACHMENTS_ENABLED") == "true" && messenger.AttachmentDiskSpace() {
		server.Attachments = messenger.AttachmentDiskSpace
	}
	// Installed provider is fail-closed until the real signed owner
	// authority, trusted observation and exact deployment/recovery composition
	// are separately reviewed. A request can never fall back to legacy 2/8.
	if state:=configureVoiceStartupWithRegular(ctx,&server,os.Getenv,installedVoicePrivateProvider(scope,os.Getenv),installedVoiceDirectProvider(scope,os.Getenv),installedRegularDirectProvider(os.Getenv));state!="off"&&state!="canary-ready"&&state!="supervised-direct-ready"&&state!="regular-direct-ready"&&state!="synthetic-fixture-ready"{log.Print("voice disabled: "+state)}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if err := store.CleanupNonces(ctx, now); err != nil {
					log.Print("messenger maintenance cleanup deferred")
				}
			}
		}
	}()
	return platform.Serve(ctx, platform.Env("PHARA_MESSENGER_ADDR", "127.0.0.1:8080"), server.Handler())
}
