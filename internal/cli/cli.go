package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
)

const keyringService = "Phara CLI"

const usage = `Phara
  phara [--server URL] login [--no-browser]
  phara [--server URL] logout
  phara [--server URL] search "запрос" [--exact] [--offset N] [--json]
  phara [--server URL] doc get ID [--draft] [--json]
  phara [--server URL] doc save ID --version VERSION --file PATH [--draft] [--json]
  phara [--server URL] doc publish ID --version VERSION [--expected-common N --choice common|draft] [--json]
  phara [--server URL] task search QUERY --space ID [--include-archived] [--completion open|completed] [--exact] [--offset N] [--json]
  phara [--server URL] task get ID [--json]
  phara [--server URL] task people QUERY --space ID [--json]
  phara [--server URL] task create --space ID --file PATH [--key KEY]
  phara [--server URL] task update ID --version N --file PATH
  phara [--server URL] task transition ID --version N --to STATUS
  phara [--server URL] task link|unlink ID --version N (--document ID | --parent ID | --blocks ID | --blocked-by ID)
  phara [--server URL] agent run [--doc ID] [--task ID] [--source ID] [--attachment-source ID] [--attachment-input ID] [--after task:ID=doc:ID] --instruction TEXT [--key KEY]
  phara [--server URL] agent run --create-tasks-in ID [--source-doc ID] --instruction TEXT
  phara [--server URL] agent list | status ID | cancel ID | retry ID (--doc ID | --task ID | --create)
  phara [--server URL] agent resolve ID --item ID --file PATH
  phara serve | migrate | check URL

Адрес можно задать через PHARA_URL. Для автоматизации передайте PHARA_TOKEN из хранилища секретов.
В doc save укажите --file - для чтения Markdown из стандартного ввода.
`

type failure struct {
	Code    string          `json:"error"`
	Message string          `json:"message"`
	Details json.RawMessage `json:"details,omitempty"`
	exit    int
}

func (e *failure) Error() string { return e.Message }

func fail(code, message string, exit int) *failure {
	return &failure{Code: code, Message: message, exit: exit}
}

func Handles(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "login", "logout", "search", "doc", "task", "agent", "help", "--help", "-h", "--server", "-server":
		return true
	default:
		return strings.HasPrefix(args[0], "--server=")
	}
}

type client struct {
	origin string
	token  string
	http   http.Client
}

func Run(ctx context.Context, args []string) int {
	err := run(ctx, args)
	if err == nil {
		return 0
	}
	var diagnostic *failure
	if !errors.As(err, &diagnostic) {
		diagnostic = fail("cli-error", "Не удалось выполнить команду.", 1)
	}
	_ = json.NewEncoder(os.Stderr).Encode(diagnostic)
	return diagnostic.exit
}

func run(ctx context.Context, args []string) error {
	global := flags("phara")
	server := global.String("server", os.Getenv("PHARA_URL"), "")
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(os.Stdout, usage)
			return nil
		}
		return fail("usage", err.Error(), 2)
	}
	args = global.Args()
	if len(args) == 0 || args[0] == "help" {
		fmt.Fprint(os.Stdout, usage)
		return nil
	}
	origin, err := cliOrigin(*server)
	if err != nil {
		return err
	}
	c := &client{origin: origin, http: http.Client{
		Timeout:       18 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	switch args[0] {
	case "login":
		return c.login(ctx, args[1:])
	case "logout":
		if len(args) != 1 {
			return fail("usage", "Команда logout не принимает аргументы.", 2)
		}
		return c.logout(ctx)
	case "search", "doc", "task", "agent":
		token := os.Getenv("PHARA_TOKEN")
		if token == "" {
			token, err = keyring.Get(keyringService, origin)
			if err != nil {
				return fail("cli-credentials", "Войдите через phara login или передайте токен служебной записи через PHARA_TOKEN.", 3)
			}
		}
		c.token = token
		if args[0] == "search" {
			return c.search(ctx, args[1:])
		}
		if args[0] == "agent" {
			return c.agent(ctx, args[1:])
		}
		if args[0] == "task" {
			return c.task(ctx, args[1:])
		}
		return c.document(ctx, args[1:])
	default:
		return fail("usage", "Неизвестная команда. Список команд выводит phara help.", 2)
	}
}

func flags(name string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	return f
}

func cliOrigin(value string) (string, error) {
	if value == "" {
		value = "http://127.0.0.1:8080"
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery ||
		parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") ||
		(parsed.Scheme != "https" && (parsed.Scheme != "http" || (parsed.Hostname() != "localhost" && !net.ParseIP(parsed.Hostname()).IsLoopback()))) {
		return "", fail("server-url", "Укажите HTTPS-адрес Phara или локальный HTTP-адрес.", 2)
	}
	host, port := strings.ToLower(parsed.Hostname()), parsed.Port()
	if port == "" || (port == "443" && parsed.Scheme == "https") || (port == "80" && parsed.Scheme == "http") {
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	} else {
		host = net.JoinHostPort(host, port)
	}
	return parsed.Scheme + "://" + host, nil
}

func (c *client) call(ctx context.Context, method, path, media, version string, body []byte, output any) error {
	return c.callWithHeaders(ctx, method, path, media, version, body, output, nil, method != http.MethodGet && version != "")
}

func (c *client) callWithHeaders(ctx context.Context, method, path, media, version string, body []byte, output any, headers http.Header, writing bool) error {
	request, err := http.NewRequestWithContext(ctx, method, c.origin+path, bytes.NewReader(body))
	if err != nil {
		return fail("request", "Некорректный запрос CLI.", 2)
	}
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	if version != "" {
		request.Header.Set("If-Match", strconv.Quote(version))
		request.Header.Set("X-Phara-Document-Tasks", "1")
	}
	if media != "" {
		request.Header.Set("Content-Type", media)
	}
	for name, values := range headers {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	response, err := c.http.Do(request)
	if err != nil {
		return connectionError(writing)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var reason struct{ Error string }
		data, _ := io.ReadAll(io.LimitReader(response.Body, 2<<20))
		_ = json.Unmarshal(data, &reason)
		return apiFailure(response.StatusCode, reason.Error, data, writing)
	}
	err = json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(output)
	if err != nil {
		return connectionError(writing)
	}
	return nil
}

func connectionError(writing bool) error {
	if writing {
		return fail("unknown-result", "Результат записи неизвестен. Перечитайте документ перед повтором.", 6)
	}
	return fail("connection", "Не удалось получить ответ Phara.", 6)
}

func apiFailure(status int, code string, details json.RawMessage, writing bool) error {
	if writing && (status == http.StatusBadGateway || status == http.StatusGatewayTimeout) {
		return connectionError(true)
	}
	if code == "" {
		code = "http-error"
	}
	switch {
	case status == http.StatusUnauthorized:
		return fail(code, "Доступ CLI недействителен. Войдите снова или обновите токен.", 3)
	case code == "agent-target":
		return fail(code, "Для поручения выберите опубликованные документы, которые вам доступны для правки.", 4)
	case code == "agent-input":
		return fail(code, "Проверьте текст поручения, документы и источники.", 2)
	case code == "agent-state":
		return fail(code, "Действие недоступно для текущего состояния поручения. Обновите его результат.", 5)
	case code == "agent-key":
		return fail(code, "Этот ключ уже использован для другого поручения.", 5)
	case code == "tasks-disabled":
		return fail(code, "Модуль задач закрыт на сервере.", 4)
	case writing && strings.HasPrefix(code, "task-"):
		exit := 1
		if status == http.StatusBadRequest {
			exit = 2
		} else if status == http.StatusConflict {
			exit = 5
		}
		err := fail(code, fmt.Sprintf("Изменение карточки отклонено (HTTP %d).", status), exit)
		err.Details = details
		return err
	case code == "agent-disabled":
		return fail(code, "На сервере не включён провайдер поручений.", 1)
	case code == "agent-policy":
		return fail(code, "Для каждого выбранного документа нужно разрешение на передачу в OpenAI и разрешённая модель.", 4)
	case status == http.StatusForbidden || status == http.StatusNotFound:
		return fail(code, "Документ недоступен для этой операции.", 4)
	case status == http.StatusPreconditionFailed:
		return fail(code, "Версия изменилась. Перечитайте документ или черновик.", 5)
	case code == "publish-conflict":
		err := fail(code, "Правки пересекаются. Выберите вариант для каждого фрагмента.", 5)
		err.Details = details
		return err
	case code == "document-markdown":
		return fail(code, "Часть Markdown нельзя перенести в структуру Phara. Проверьте формат документа.", 1)
	case code == "document-mode":
		return fail(code, "Для ручного режима используйте --draft. Совместный документ сохраняется напрямую.", 1)
	default:
		return fail(code, fmt.Sprintf("Phara вернул ошибку HTTP %d.", status), 1)
	}
}

func (c *client) search(ctx context.Context, args []string) error {
	if len(args) < 1 {
		return fail("usage", "Укажите запрос для поиска.", 2)
	}
	f := flags("search")
	machine := f.Bool("json", false, "")
	exact := f.Bool("exact", false, "")
	offset := f.Int("offset", 0, "")
	if err := f.Parse(args[1:]); err != nil || f.NArg() != 0 || *offset < 0 {
		return fail("usage", "Проверьте параметры phara search.", 2)
	}
	query := url.Values{"q": {args[0]}}
	if *exact {
		query.Set("exact", "1")
	}
	if *offset != 0 {
		query.Set("offset", strconv.Itoa(*offset))
	}
	var result json.RawMessage
	if err := c.call(ctx, http.MethodGet, "/api/v1/documents/search?"+query.Encode(), "", "", nil, &result); err != nil {
		return err
	}
	if *machine {
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	var page struct {
		Results []struct {
			DocumentID                         int64
			Title, Space, Before, Match, After string
		}
		NextOffset int
	}
	if err := json.Unmarshal(result, &page); err != nil {
		return err
	}
	for _, item := range page.Results {
		fmt.Fprintf(os.Stdout, "%d\t%s · %s\n%s\n", item.DocumentID, item.Title, item.Space, strings.TrimSpace(item.Before+item.Match+item.After))
	}
	if page.NextOffset > 0 {
		fmt.Fprintf(os.Stderr, "Следующая страница — --offset %d\n", page.NextOffset)
	}
	return nil
}

type choices []string

func (c *choices) String() string { return strings.Join(*c, ",") }

func (c *choices) Set(value string) error {
	if value != "common" && value != "draft" {
		return errors.New("допустимые варианты: common, draft")
	}
	*c = append(*c, value)
	return nil
}

func (c *client) document(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return fail("usage", "Укажите действие и идентификатор документа.", 2)
	}
	id, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || id < 1 {
		return fail("usage", "Идентификатор документа должен быть положительным числом.", 2)
	}
	base := "/api/v1/documents/" + strconv.FormatInt(id, 10)
	mode := args[0]
	f := flags("doc " + mode)
	machine := f.Bool("json", false, "")
	draft := new(bool)
	version, file := new(string), new(string)
	expected := new(int64)
	var selections choices
	switch mode {
	case "get":
		draft = f.Bool("draft", false, "")
	case "save":
		draft = f.Bool("draft", false, "")
		version = f.String("version", "", "")
		file = f.String("file", "", "")
	case "publish":
		version = f.String("version", "", "")
		expected = f.Int64("expected-common", 0, "")
		f.Var(&selections, "choice", "")
	default:
		return fail("usage", "Доступные действия: doc get, doc save и doc publish.", 2)
	}
	if err := f.Parse(args[2:]); err != nil || f.NArg() != 0 || (mode != "get" && *version == "") {
		return fail("usage", "Проверьте параметры команды и укажите --version при записи.", 2)
	}
	if *draft {
		base += "/draft"
	}
	route, method, media := base+"/markdown", http.MethodGet, ""
	var body []byte
	switch mode {
	case "save":
		body, err = markdownFile(*file)
		if err != nil {
			return err
		}
		method, media = http.MethodPut, "text/markdown"
	case "publish":
		if (*expected == 0) != (len(selections) == 0) || *expected < 0 {
			return fail("usage", "Для разрешения конфликта укажите --expected-common и варианты --choice.", 2)
		}
		input := map[string]any{}
		if *expected != 0 {
			input["expectedVersion"] = *expected
			input["choices"] = selections
		}
		body, _ = json.Marshal(input)
		route, method, media = base+"/draft/publish", http.MethodPost, "application/json"
	}
	var result json.RawMessage
	if err := c.call(ctx, method, route, media, *version, body, &result); err != nil {
		return err
	}
	if *machine {
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	var document struct{ Markdown, Version string }
	if err := json.Unmarshal(result, &document); err != nil {
		return err
	}
	if mode == "get" {
		_, err = fmt.Fprint(os.Stdout, document.Markdown)
	} else {
		_, err = fmt.Fprintln(os.Stdout, document.Version)
	}
	return err
}

func markdownFile(path string) ([]byte, error) {
	if path == "" {
		return nil, fail("usage", "Укажите --file PATH или --file -.", 2)
	}
	var source io.Reader = os.Stdin
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return nil, fail("file", "Не удалось открыть файл Markdown.", 2)
		}
		defer file.Close()
		source = file
	}
	const limit = 2 << 20
	bytes, err := io.ReadAll(io.LimitReader(source, limit+1))
	if err != nil || len(bytes) > limit {
		return nil, fail("file", "Не удалось прочитать Markdown размером до 2 МБ.", 2)
	}
	return bytes, nil
}
