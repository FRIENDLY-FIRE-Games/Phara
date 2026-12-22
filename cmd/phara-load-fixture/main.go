// phara-load-fixture populates an empty, already migrated Phara load-test database.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/collaboration"
)

const (
	spaces        = 5
	folders       = 10
	perFolder     = 200
	documentCount = spaces * folders * perFolder
	userCount     = 50
)

type fixture struct {
	Documents     int    `json:"documents"`
	Collaborative int    `json:"collaborative"`
	Tasks         int    `json:"tasks,omitempty"`
	Users         []user `json:"users"`
}

type user struct {
	Email  string `json:"email"`
	Token  string `json:"token"`
	Role   string `json:"role"`
	Space  int    `json:"space"`
	Folder string `json:"folder"`
	First  int    `json:"first"`
	Count  int    `json:"count"`
}

func main() {
	output := flag.String("out", "", "path for browser fixture credentials")
	tasks := flag.Bool("tasks", false, "include 10,000 task cards for mixed load")
	flag.Parse()
	if *output == "" || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: phara-load-fixture -out PATH [-tasks] (requires an empty migrated database)")
		os.Exit(2)
	}
	if err := prepare(*output, *tasks); err != nil {
		fmt.Fprintln(os.Stderr, "phara load fixture:", err)
		os.Exit(1)
	}
	fmt.Printf("Prepared %d documents and %d browser sessions.\n", documentCount, userCount)
	if *tasks {
		fmt.Printf("Prepared %d task cards.\n", documentCount)
	}
}

func prepare(output string, tasks bool) error {
	if os.Getenv("DATABASE_URL") == "" && os.Getenv("PGDATABASE") == "" {
		return errors.New("set DATABASE_URL or PGDATABASE for an isolated test database")
	}
	if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
		return errors.New("fixture output must be a new file")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	db, err := pgx.Connect(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return errors.New("could not connect to PostgreSQL")
	}
	defer db.Close(context.Background())
	file, err := os.CreateTemp(filepath.Dir(output), ".phara-load-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()

	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "LOCK phara_accounts,phara_spaces,phara_documents IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		var empty bool
		if err := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM phara_accounts)
			AND NOT EXISTS(SELECT 1 FROM phara_spaces) AND NOT EXISTS(SELECT 1 FROM phara_documents)`).Scan(&empty); err != nil {
			return err
		}
		if !empty {
			return errors.New("the fixture requires an empty Phara database")
		}
		result, err := seed(ctx, tx)
		if err != nil {
			return err
		}
		if tasks {
			if err := seedTasks(ctx, tx); err != nil {
				return err
			}
			result.Tasks = documentCount
		}
		if err := json.NewEncoder(file).Encode(result); err != nil {
			return err
		}
		return file.Close()
	})
	if err != nil {
		return err
	}
	return os.Link(file.Name(), output)
}

func seed(ctx context.Context, tx pgx.Tx) (fixture, error) {
	var result fixture
	_, err := tx.Exec(ctx, `
		INSERT INTO phara_accounts(id,email,activated_at,totp_secret) OVERRIDING SYSTEM VALUE
		SELECT n,CASE WHEN n=1 THEN 'owner-load@example.test' ELSE 'load-' || (n-1) || '@example.test' END,now(),''
		FROM generate_series(1,51) n;
		INSERT INTO phara_teams(id,name) OVERRIDING SYSTEM VALUE VALUES (1,'Load editors'),(2,'Load readers');
		INSERT INTO phara_team_members(team_id,account_id)
		SELECT CASE WHEN n<=26 THEN 1 ELSE 2 END,n FROM generate_series(2,51) n;
		INSERT INTO phara_spaces(id,name,owner_id) OVERRIDING SYSTEM VALUE
		SELECT n,'Пространство нагрузки ' || n,1 FROM generate_series(1,5) n;
		INSERT INTO phara_space_domains(space_id,domain)
		SELECT n,'example.test' FROM generate_series(1,5) n;
		INSERT INTO phara_space_teams(space_id,team_id,role)
		SELECT n,1,'editor' FROM generate_series(1,4) n UNION ALL
		SELECT n,2,'reader' FROM generate_series(1,3) n;
		INSERT INTO phara_folders(id,space_id,name) OVERRIDING SYSTEM VALUE
		SELECT n,(n-1)/10+1,'Папка нагрузки ' || ((n-1)%10+1) FROM generate_series(1,50) n;
		INSERT INTO phara_documents(id,space_id,folder_id,version,mode) OVERRIDING SYSTEM VALUE
		SELECT n,(n-1)/2000+1,(n-1)/200+1,1,CASE WHEN n%5=0 THEN 'collaborative' ELSE 'manual' END
		FROM generate_series(1,10000) n;
		SELECT setval(pg_get_serial_sequence('phara_accounts','id'),51);
		SELECT setval(pg_get_serial_sequence('phara_teams','id'),2);
		SELECT setval(pg_get_serial_sequence('phara_spaces','id'),5);
		SELECT setval(pg_get_serial_sequence('phara_folders','id'),50);
		SELECT setval(pg_get_serial_sequence('phara_documents','id'),10000);`)
	if err != nil {
		return result, err
	}
	result.Documents = documentCount
	sessions := make([][]any, 0, userCount)
	for i := range userCount {
		role, available := "editor", 4
		if i >= userCount/2 {
			role, available = "reader", 3
		}
		space, folder := i%available+1, (i/available+i%available)%folders+1
		token := base64.RawURLEncoding.EncodeToString(random())
		hash := sha256.Sum256([]byte(token))
		sessions = append(sessions, []any{hash[:], i + 2, time.Now().Add(4 * time.Hour)})
		result.Users = append(result.Users, user{
			Email: fmt.Sprintf("load-%d@example.test", i+1), Token: token, Role: role, Space: space,
			Folder: fmt.Sprintf("Папка нагрузки %d", folder), First: ((space-1)*folders+folder-1)*perFolder + 1, Count: perFolder,
		})
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"phara_web_sessions"}, []string{"token_hash", "account_id", "expires_at"}, pgx.CopyFromRows(sessions)); err != nil {
		return result, err
	}
	var checkpoints, links [][]any
	index := 0
	versions := pgx.CopyFromFunc(func() ([]any, error) {
		if index == documentCount {
			return nil, nil
		}
		index++
		space := (index-1)/(folders*perFolder) + 1
		first := (index-1)/perFolder*perFolder + 1
		next := first + (index-first+1)%perFolder
		title := fmt.Sprintf("Документ нагрузки %05d", index)
		body, err := documentBody(index, space, next, first)
		if err != nil {
			return nil, err
		}
		links = append(links, []any{index, 1, 0, next, "Следующий документ в папке"})
		if first != index && first != next {
			links = append(links, []any{index, 1, 1, first, "Общий порядок работы"})
		}
		if index%5 == 0 {
			checkpoint, err := collaboration.SeedDocument(title, body)
			if err != nil {
				return nil, err
			}
			checkpoints = append(checkpoints, []any{index, checkpoint})
		}
		return []any{index, 1, title, body, 1}, nil
	})
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"phara_document_versions"}, []string{"document_id", "version", "title", "body", "author_id"}, versions); err != nil {
		return result, err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"phara_document_mentions"}, []string{"source_id", "source_version", "position", "target_id", "quote"}, pgx.CopyFromRows(links)); err != nil {
		return result, err
	}
	_, err = tx.CopyFrom(ctx, pgx.Identifier{"phara_collaborative_documents"}, []string{"document_id", "checkpoint"}, pgx.CopyFromRows(checkpoints))
	result.Collaborative = len(checkpoints)
	return result, err
}

func random() []byte {
	value := make([]byte, 32)
	_, _ = rand.Read(value)
	return value
}

type block struct {
	Type    string  `json:"type"`
	Text    string  `json:"text,omitempty"`
	Content []block `json:"content,omitempty"`
	Marks   []mark  `json:"marks,omitempty"`
}

type mark struct {
	Type  string            `json:"type"`
	Attrs map[string]string `json:"attrs"`
}

func documentBody(id, space, next, first int) (json.RawMessage, error) {
	paragraph := func(value string) block {
		return block{Type: "paragraph", Content: []block{{Type: "text", Text: value}}}
	}
	link := func(label string, target int) block {
		return block{Type: "paragraph", Content: []block{{Type: "text", Text: label, Marks: []mark{{
			Type: "link", Attrs: map[string]string{"href": fmt.Sprintf("/?space=%d&document=%d", space, target)},
		}}}}}
	}
	content := []block{paragraph(fmt.Sprintf("Фарапроверка%05d. Инструкция для команды.", id))}
	topics := []string{"Обзор выпуска. ", "Сверка параметров сервера. ", "Проверка журнала изменений. ", "Настройка рабочей среды. "}
	for j := range 3 + id%9 {
		content = append(content, paragraph(strings.Repeat(topics[(id+j)%len(topics)], 4+(id+j)%9)))
	}
	if id%12 == 0 {
		content = append(content, paragraph("Процедура дежурства и передачи смены."))
	}
	content = append(content, block{Type: "table", Content: []block{{Type: "tableRow", Content: []block{
		{Type: "tableCell", Content: []block{paragraph("Параметр проверки")}},
		{Type: "tableCell", Content: []block{paragraph(fmt.Sprintf("таблицанагрузки%05d", id))}},
	}}}})
	content = append(content,
		block{Type: "codeBlock", Content: []block{{Type: "text", Text: fmt.Sprintf("phara-check --fixture-id=%05d", id)}}},
		link("Следующий документ в папке", next),
	)
	if id != first && next != first {
		content = append(content, link("Общий порядок работы", first))
	}
	return json.Marshal(block{Type: "doc", Content: content})
}
