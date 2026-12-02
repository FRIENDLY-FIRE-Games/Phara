package cli

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/zalando/go-keyring"
)

func (c *client) login(ctx context.Context, args []string) error {
	flags := flags("login")
	noBrowser := flags.Bool("no-browser", false, "")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return fail("usage", "Доступный параметр входа — --no-browser.", 2)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return fail("cli-loopback", "Не удалось открыть локальный порт для входа.", 6)
	}
	defer listener.Close()
	redirectURI := "http://" + listener.Addr().String() + "/callback"
	verifier, state := randomSecret(), randomSecret()
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	params := url.Values{"cli": {"1"}, "redirect_uri": {redirectURI}, "challenge": {challenge}, "state": {state}}
	webURL := c.origin + "/?" + params.Encode()
	codes := make(chan string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Referrer-Policy", "no-referrer")
		code := r.URL.Query().Get("code")
		returnedState := r.URL.Query().Get("state")
		decoded, decodeErr := base64.RawURLEncoding.Strict().DecodeString(code)
		if r.Host != listener.Addr().String() || decodeErr != nil || len(decoded) != 32 ||
			subtle.ConstantTimeCompare([]byte(state), []byte(returnedState)) != 1 {
			http.Error(w, "Не удалось подтвердить вход в CLI.", http.StatusBadRequest)
			return
		}
		fmt.Fprintln(w, "Код Phara получен. Вернитесь в терминал.")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		select {
		case codes <- code:
		default:
		}
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	fmt.Fprintln(os.Stderr, "Подтвердите подключение CLI в браузере.")
	fmt.Fprintln(os.Stderr, webURL)
	if !*noBrowser {
		launchBrowser(webURL)
	}
	wait, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var code string
	select {
	case code = <-codes:
	case <-wait.Done():
		return fail("cli-login-timeout", "Подтверждение входа не получено.", 6)
	}
	body, _ := json.Marshal(map[string]string{"redirectURI": redirectURI, "code": code, "verifier": verifier})
	var result struct{ Token string }
	if err := c.call(ctx, http.MethodPost, "/api/v1/auth/token", "application/json", "", body, &result); err != nil {
		return err
	}
	if result.Token == "" {
		return fail("cli-credentials", "Сервер не вернул доступ CLI.", 3)
	}
	previous, _ := keyring.Get(keyringService, c.origin)
	if err := keyring.Set(keyringService, c.origin, result.Token); err != nil {
		c.revokeToken(ctx, result.Token)
		return fail("keyring", "Системное хранилище учётных данных недоступно.", 3)
	}
	if previous != "" && previous != result.Token {
		c.revokeToken(ctx, previous)
	}
	fmt.Fprintln(os.Stdout, "CLI подключён к "+c.origin)
	return nil
}

func (c *client) revokeToken(ctx context.Context, token string) error {
	c.token = token
	var result struct{ Revoked bool }
	return c.call(ctx, http.MethodPost, "/api/v1/auth/revoke", "", "", nil, &result)
}

func (c *client) logout(ctx context.Context) error {
	token, err := keyring.Get(keyringService, c.origin)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fail("keyring", "Системное хранилище учётных данных недоступно.", 3)
	}
	if err := c.revokeToken(ctx, token); err != nil {
		return err
	}
	if err := keyring.Delete(keyringService, c.origin); err != nil {
		return fail("keyring", "Доступ отозван. Не удалось удалить локальную запись из системного хранилища.", 3)
	}
	fmt.Fprintln(os.Stdout, "Подключение CLI отозвано.")
	return nil
}

func randomSecret() string {
	bytes := make([]byte, 32)
	_, _ = rand.Read(bytes)
	return base64.RawURLEncoding.EncodeToString(bytes)
}

func launchBrowser(destination string) {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", destination)
	case "darwin":
		command = exec.Command("open", destination)
	default:
		command = exec.Command("xdg-open", destination)
	}
	if command.Start() == nil {
		go func() { _ = command.Wait() }()
	}
}
