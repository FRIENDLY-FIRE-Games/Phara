package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/cli"
	"phara/internal/platform"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if cli.Handles(os.Args[1:]) {
		os.Exit(cli.Run(ctx, os.Args[1:]))
	}
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 2 && args[0] == "presence-private-local-state" {
		return platform.CheckPresenceLocalState(ctx,args[1])
	}
	if len(args) == 2 && args[0] == "presence-private-file-metadata" {
		return platform.CheckPresencePrivateMetadata(args[1])
	}
	if len(args) == 2 && args[0] == "check" {
		return checkHTTP(ctx, args[1])
	}
	adminCommand := len(args) == 3 && args[0] == "admin" && (args[1] == "init" || args[1] == "recover-totp")
	directCommand:=len(args)==1&&args[0]=="voice-direct-authority"||len(args)==2&&args[0]=="voice-direct-plan"
	seedCommand:=len(args)==1&&args[0]=="quiet-virgin-seed-provision"
	if !adminCommand && !directCommand && !seedCommand && (len(args) != 1 || (args[0] != "serve" && args[0] != "migrate")) {
		return errors.New("usage: phara serve | phara migrate | phara check <readiness-url> | phara admin init <email> | phara admin recover-totp <email> | phara voice-direct-plan <permit> | phara voice-direct-authority | phara quiet-virgin-seed-provision")
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" && os.Getenv("PGDATABASE") == "" {
		return errors.New("set DATABASE_URL or PGDATABASE")
	}
	db, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return errors.New("invalid PostgreSQL connection configuration")
	}
	defer db.Close()

	if args[0] == "migrate" {
		migrationCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err:=requireVoiceM069MigrationApproval(migrationCtx,db);err!=nil{return err}
		return migrate(migrationCtx, db)
	}
	accounts, err := auth.New(db, envOr("PHARA_BASE_URL", "http://localhost:8080"), os.Getenv("PHARA_AUTH_KEY"))
	if err != nil {
		return err
	}
	if directCommand{return directOwnerCommand(ctx,accounts,args)}
	if seedCommand{return provisionOwnerQuietSeed(ctx,accounts)}
	if adminCommand {
		return sendAdminLink(ctx, accounts, smtpConfig(), args[1], args[2])
	}

	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = checkSchema(startup, db)
	cancel()
	if err != nil {
		return fmt.Errorf("start Phara: %w", err)
	}

	rankEnabled := envOr("PHARA_RANKED_ORDER_ENABLED", "0")
	if rankEnabled != "0" && rankEnabled != "1" {
		return errors.New("PHARA_RANKED_ORDER_ENABLED must be 0 or 1")
	}
	if rankEnabled == "1" {
		check, done := context.WithTimeout(ctx, 10*time.Second)
		err = auth.CheckRankedSchema(check, db)
		done()
		if err != nil { return fmt.Errorf("start ranked order: %w", err) }
	}
	dataDir := envOr("PHARA_DATA_DIR", "data")
	documentImages := filepath.Join(dataDir, "attachments")
	if err := checkDataDirectory(documentImages); err != nil {
		return fmt.Errorf("check application data directory: %w", err)
	}
	webFiles := os.DirFS(envOr("PHARA_WEB_DIR", "web/dist"))
	readiness := func(ctx context.Context) error {
		if err := checkSchema(ctx, db); err != nil { return err }
		if rankEnabled == "1" { return auth.CheckRankedSchema(ctx, db) }
		return nil
	}
	accounts.SetDiagnosticsReadiness(readiness)
	handler, err := newHandler(webFiles, readiness)
	if err != nil {
		return err
	}
	tasksEnabled := envOr("PHARA_TASKS_ENABLED", "1")
	if tasksEnabled != "0" && tasksEnabled != "1" {
		return errors.New("PHARA_TASKS_ENABLED must be 0 or 1")
	}
	if tasksEnabled == "0" {
		accounts.DisableTasks()
	}
	if err := accounts.SetServerName(os.Getenv("PHARA_SERVER_NAME")); err != nil {
		return err
	}
	reserve, err := strconv.ParseInt(envOr("PHARA_UPLOAD_DISK_RESERVE_BYTES", strconv.FormatInt(auth.DefaultUploadDiskReserveBytes, 10)), 10, 64)
	if err != nil {
		return errors.New("PHARA_UPLOAD_DISK_RESERVE_BYTES must be a positive integer in the supported range")
	}
	if err := accounts.SetUploadDiskReserve(reserve); err != nil {
		return err
	}
	profileDetailsEnabled := envOr("PHARA_PROFILE_DETAILS_ENABLED", "0")
	if profileDetailsEnabled != "0" && profileDetailsEnabled != "1" {
		return errors.New("PHARA_PROFILE_DETAILS_ENABLED must be 0 or 1")
	}
	if profileDetailsEnabled == "1" {
		accounts.EnableProfileDetails()
	}
	visualBoardRead := envOr("PHARA_VISUAL_BOARD_READ_ENABLED", "0")
	if visualBoardRead != "0" && visualBoardRead != "1" {
		return errors.New("PHARA_VISUAL_BOARD_READ_ENABLED must be 0 or 1")
	}
	if visualBoardRead == "1" {
		if err := accounts.EnableVisualBoardRead(ctx); err != nil {
			return err
		}
	}
	visualBoardComments := envOr("PHARA_VISUAL_BOARD_COMMENTS_ENABLED", "0")
	if visualBoardComments != "0" && visualBoardComments != "1" {
		return errors.New("PHARA_VISUAL_BOARD_COMMENTS_ENABLED must be 0 or 1")
	}
	if visualBoardComments == "1" {
		if err := accounts.EnableVisualBoardComments(ctx); err != nil {
			return err
		}
	}
	visualBoardLive := envOr("PHARA_VISUAL_BOARD_LIVE_ENABLED", "0")
	if visualBoardLive != "0" && visualBoardLive != "1" {
		return errors.New("PHARA_VISUAL_BOARD_LIVE_ENABLED must be 0 or 1")
	}
	if visualBoardLive == "1" {
		if err := accounts.EnableVisualBoardLive(ctx); err != nil {
			return err
		}
	}
	if err := accounts.ConfigureOrdinaryPresenceWithDND(ctx, envOr("PHARA_PRESENCE_ENABLED", "0"), envOr("PHARA_PRESENCE_DND_ENABLED", "0")); err != nil { return err }
	stopVirginEpoch,e:=startOrdinaryVirginEpochOwner(ctx,accounts);if e!=nil{return e};defer stopVirginEpoch()
	stopWorkspaceAlerts,e:=configureOrdinaryWorkspaceAlerts(ctx,accounts);if e!=nil{return e};defer stopWorkspaceAlerts()
	stopFenceDelivery,e:=startOrdinaryQuietFenceDelivery(ctx,accounts);if e!=nil{return e};defer stopFenceDelivery()
	stopMentionOwner,e:=startOrdinaryMentionOwner(ctx,accounts);if e!=nil{return e};defer stopMentionOwner()
	stopMentionSource,e:=startOrdinaryMentionAudienceSource(ctx,accounts);if e!=nil{return e};defer stopMentionSource()
	if e=accounts.ConfigureOrdinaryWorkspaceQuietControl(envOr("PHARA_WORKSPACE_QUIET_CONTROL_ENABLED","0"));e!=nil{return e}
	ctx,cancelPresenceRuntime:=context.WithCancel(ctx);defer cancelPresenceRuntime()
	stopPresencePrivate,e:=startOrdinaryPresencePrivate(ctx,accounts,cancelPresenceRuntime);if e!=nil{return e};defer stopPresencePrivate()
	accounts.Register(handler)
	closeDirect,e:=configureDirectOwner(ctx,accounts,handler);if e!=nil{return e};defer closeDirect()
	if rankEnabled == "1" {
		if err := accounts.RegisterRankedOrder(ctx, handler); err != nil { return err }
	}
	accounts.RegisterClientReleases(handler, os.DirFS(envOr("PHARA_CLIENT_RELEASE_DIR", "client-releases")))
	accounts.RegisterDocumentImages(handler, documentImages)
	attachmentLimit, err := strconv.ParseInt(envOr("PHARA_TASK_ATTACHMENT_MAX_BYTES", "26214400"), 10, 64)
	if err != nil || attachmentLimit < 1 {
		return errors.New("PHARA_TASK_ATTACHMENT_MAX_BYTES must be a positive integer")
	}
	accounts.RegisterTaskAttachments(handler, documentImages, attachmentLimit)
	accounts.RegisterAccountMail(ctx, handler, smtpConfig())
	go accounts.RunAuditCleanup(ctx)
	if tasksEnabled == "1" {
		go accounts.RunTaskDeadlineNotifications(ctx)
	}
	address := envOr("PHARA_ADDR", "127.0.0.1:8080")
	if err := accounts.RegisterAgent(ctx, handler, address, os.Getenv("PHARA_AGENT_PREVIEW") == "1", os.Getenv("PHARA_OPENAI_API_KEY"), documentImages); err != nil {
		return err
	}
	return serve(ctx, address, handler)
}

func smtpConfig() auth.SMTP {
	return auth.SMTP{
		Address: os.Getenv("PHARA_SMTP_ADDRESS"), From: os.Getenv("PHARA_SMTP_FROM"),
		Username: os.Getenv("PHARA_SMTP_USER"), Password: os.Getenv("PHARA_SMTP_PASSWORD"),
		Mode: envOr("PHARA_SMTP_MODE", "starttls"),
	}
}

func sendAdminLink(ctx context.Context, accounts *auth.Service, transport auth.SMTP, command, email string) error {
	if err := transport.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if command == "recover-totp" {
		address, link, err := accounts.IssueTOTPRecovery(ctx, email)
		if err != nil {
			return err
		}
		if err := transport.SendTOTPRecovery(ctx, address, link); err != nil {
			return fmt.Errorf("SMTP did not confirm the TOTP recovery message (%T); retry for the same address", err)
		}
		log.Print("TOTP recovery email sent")
		return nil
	}
	address, link, err := accounts.IssueFirstAdmin(ctx, email)
	if err != nil {
		return err
	}
	if err := transport.SendActivation(ctx, address, link, true); err != nil {
		return fmt.Errorf("SMTP did not confirm the activation message (%T); retry for the same address", err)
	}
	log.Print("activation email sent")
	return nil
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func checkDataDirectory(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".phara-write-check-*")
	if err != nil {
		return err
	}
	return errors.Join(probe.Close(), os.Remove(probe.Name()))
}

func checkHTTP(ctx context.Context, address string) error {
	client := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("readiness check: HTTP %d", resp.StatusCode)
	}
	return nil
}

func serve(ctx context.Context, address string, handler http.Handler) error {
	server := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		// Bound slow request bodies; do not time-limit outgoing update downloads.
		ReadTimeout:    10 * time.Minute,
		MaxHeaderBytes: 64 << 10,
		IdleTimeout:    60 * time.Second,
	}
	stopped := make(chan error, 1)
	go func() {
		log.Printf("Phara listening on %s", address)
		stopped <- server.ListenAndServe()
	}()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}
