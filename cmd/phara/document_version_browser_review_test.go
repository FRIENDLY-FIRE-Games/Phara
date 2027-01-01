package main

// CI-only actual Workspace browser proof. The fixed fixture verifier admits
// only its newly marked synthetic loopback cluster, never a deployment.
import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
)

func TestDocumentVersionBrowserActualPG(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("PHARA_DOCUMENT_VERSION_WEB_DIR") != "/source/web/dist" {
		t.Fatal("exact isolated hosted saved document version browser fixture required")
	}
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_tasks_fixture" {
		t.Fatal("wrong fixture database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	db, cleanup := newMigrationFixtureDB(t, ctx, admin, cfg.Copy(), "doc_version_browser")
	defer cleanup()
	if err = migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err = checkSchema(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret)
		VALUES ('owner@example.test',now(),''),('editor@example.test',now(),''),('reader@example.test',now(),'');
		INSERT INTO phara_spaces(name,owner_id) VALUES ('Operations',1);
		INSERT INTO phara_teams(name) VALUES ('Editors'),('Readers');
		INSERT INTO phara_team_members(team_id,account_id) VALUES (1,2),(2,3);
		INSERT INTO phara_space_domains(space_id,domain) VALUES (1,'example.test');
		INSERT INTO phara_space_teams(space_id,team_id,role) VALUES (1,1,'editor'),(1,2,'reader')`); err != nil {
		t.Fatal(err)
	}
	tokens := make([]string, 3)
	for i := range tokens {
		raw := make([]byte, 32)
		if _, err = rand.Read(raw); err != nil {
			t.Fatal(err)
		}
		tokens[i] = base64.RawURLEncoding.EncodeToString(raw)
		digest := sha256.Sum256([]byte(tokens[i]))
		if _, err = db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES ($1,$2,now()+interval '1 hour',$3)`, digest[:], i+1, i==0); err != nil {
			t.Fatal(err)
		}
	}
	const origin = "http://127.0.0.1:8081"
	app, err := auth.New(db, origin, base64.StdEncoding.EncodeToString(make([]byte,32)))
	if err != nil {
		t.Fatal(err)
	}
	mux, err := newHandler(os.DirFS("/source/web/dist"), func(c context.Context) error { return checkSchema(c,db) })
	if err != nil {
		t.Fatal(err)
	}
	app.Register(mux)
	request := func(actor int, method, path, body, tag string, conditional bool) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type","application/json")
		r.Header.Set("X-Phara-Account",fmt.Sprint(actor+1))
		r.Header.Set("X-Phara-Rich-Editor","1")
		r.AddCookie(&http.Cookie{Name:"phara_session",Value:tokens[actor]})
		if conditional {
			r.Header.Set("X-Phara-Document-Version-Cache","1")
			if tag!="" {
				r.Header.Set("If-None-Match",tag)
			}
		}
		w:=httptest.NewRecorder()
		mux.ServeHTTP(w,r)
		return w
	}
	exact := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code!=status {
			t.Fatalf("unexpected fixed fixture response %d, want %d",w.Code,status)
		}
	}
	const documents="/api/spaces/1/documents"
	created:=request(1,http.MethodPost,documents,`{"title":"Saved version one","mode":"manual"}`,"",false)
	exact(created,201)
	var doc struct {ID int64 `json:"id"`}
	if json.Unmarshal(created.Body.Bytes(),&doc)!=nil||doc.ID<1 {t.Fatal("actual created document missing")}
	path:=fmt.Sprintf("%s/%d",documents,doc.ID)
	exact(request(1,http.MethodPost,path+"/publish",`{"revision":1,"baseVersion":0,"generation":1}`,"",false),200)
	exact(request(1,http.MethodPut,path+"/draft",`{"title":"Saved version two","body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"SavedVersionTwoMarker"}]}]},"baseVersion":1,"revision":0,"generation":1}`,"",false),200)
	exact(request(1,http.MethodPost,path+"/publish",`{"revision":1,"baseVersion":1,"generation":1}`,"",false),200)
	version1:=path+"/versions/1"
	version2:=path+"/versions/2"
	readerBefore:=request(2,http.MethodGet,version1,"","",true)
	exact(readerBefore,200)
	readerBeforeTag:=readerBefore.Header().Get("ETag")
	if !strings.HasPrefix(readerBeforeTag,`"phara-document-version-v1-`){t.Fatal("missing initial saved-version tag")}


	// These control endpoints are not application routes. They only exist in
	// this fixture, are loopback-only and require the fresh marker nonce.
	nonce:=os.Getenv("PHARA_FIXED_WORKSPACE_FIXTURE_NONCE")
	done:=make(chan struct{})
	var once sync.Once
	control:=http.NewServeMux()
	verified:=func(r *http.Request) bool { return r.Header.Get("X-Phara-Fixture-Nonce")==nonce && len(nonce)==64 }
	control.HandleFunc("GET /fixture",func(w http.ResponseWriter,r *http.Request){
		if !verified(r) { w.WriteHeader(403);return }
		w.Header().Set("Cache-Control","no-store")
		w.Header().Set("Content-Type","application/json")
		users:=[]map[string]any{
			{"role":"editor","space":1,"token":tokens[1]},
			{"role":"reader","space":1,"token":tokens[2]},
		}
		if err:=json.NewEncoder(w).Encode(map[string]any{"users":users,"documentId":doc.ID,"readerTag":readerBeforeTag});err!=nil {t.Error("fixture envelope error")}
	})
	control.HandleFunc("POST /done",func(w http.ResponseWriter,r *http.Request){
		if !verified(r) {w.WriteHeader(403);return}
		w.WriteHeader(204)
		once.Do(func(){close(done)})
	})
	var servers []*http.Server
	defer func(){for _,s:=range servers{_ = s.Close()}}()
	serve:=func(address string,h http.Handler){
		t.Helper()
		ln,e:=net.Listen("tcp4",address)
		if e!=nil {t.Fatal(e)}
		s:=&http.Server{Handler:h,ReadHeaderTimeout:5*time.Second}
		servers=append(servers,s)
		go func(){if e:=s.Serve(ln);e!=nil && e!=http.ErrServerClosed {t.Error("fixture listener error")}}()
	}
	serve("127.0.0.1:8081",mux)
	serve("127.0.0.1:19085",control)
	t.Log("actual current Workspace74 compiled saved-version browser listeners ready")
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("browser fixture did not complete")
	}

	// The browser used the same reader session, actually logged out and proved
	// freshness. Re-use its previous token explicitly to check server-side
	// session revocation rather than relying merely on removal of the cookie.
	ended:=request(2,http.MethodGet,version1,"",readerBeforeTag,true)
	exact(ended,401)
	if ended.Header().Get("ETag")!="" {t.Fatal("ended session received prior validator")}
	// Every read, including a real empty 304, retains the original read audit.
	audits:=func(actor int64, version int64) int {
		t.Helper()
		var n int
		if err:=db.QueryRow(ctx,`SELECT count(*) FROM phara_audit_events WHERE actor_id=$1 AND space_id=1 AND object_kind='document' AND object_id=$2 AND related_id=$3 AND action='document.version.read' AND origin='web'`,actor,doc.ID,version).Scan(&n);err!=nil {t.Fatal(err)}
		return n
	}
	before:=audits(2,1)
	editor:=request(1,http.MethodGet,version1,"","",true)
	exact(editor,200)
	old:=editor.Header().Get("ETag")
	if !strings.HasPrefix(old,`"phara-document-version-v1-`)||editor.Header().Get("Cache-Control")!="no-store"||audits(2,1)!=before+1 {t.Fatal("missing editor validator or read audit")}
	same:=request(1,http.MethodGet,version1,"",old,true)
	exact(same,304)
	if same.Body.Len()!=0||same.Header().Get("ETag")!=old||audits(2,1)!=before+2 {t.Fatal("editor did not receive empty exact match with read audit")}
	other:=request(1,http.MethodGet,version2,"",old,true)
	exact(other,200)
	if other.Header().Get("ETag")==old||!strings.Contains(other.Body.String(),"SavedVersionTwoMarker"){t.Fatal("different saved version reused prior representation")}
	exact(request(0,http.MethodPut,"/api/spaces/1/teams/1",`{"role":"reader"}`,"",false),200)
	reader:=request(1,http.MethodGet,version1,"",old,true)
	exact(reader,200)
	fresh:=reader.Header().Get("ETag")
	if fresh==old||!strings.HasPrefix(fresh,`"phara-document-version-v1-`){t.Fatal("same actor downgrade did not replace authorized version validator")}
	exact(request(1,http.MethodGet,version1,"",fresh,true),304)
	exact(request(0,http.MethodDelete,"/api/spaces/1/teams/1","","",false),200)
	denied:=request(1,http.MethodGet,version1,"",fresh,true)
	exact(denied,404)
	if denied.Header().Get("ETag")!="" {t.Fatal("revoked actor received prior version validator")}
	t.Log("PASS actual saved-version read audit on 304, distinct-version tag, same-account role downgrade, revoked and ended-session prior-tag refusal")
}
