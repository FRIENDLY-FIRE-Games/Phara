//go:build phara_rank_rehearsal

package auth

import (
 "context"
 "errors"
 "net/http"
 "os"
 "strconv"

 "github.com/jackc/pgx/v5/pgxpool"
)

// Synthetic high ledger sentinel, deliberately NOT a proposed migration
// number. This build-tag file is absent from ordinary production binaries.
const rankRehearsalSentinel = 900067
const rankRehearsalDatabase = "phara_rank_startup_additive_fixture"
const rankRehearsalOrigin = "http://127.0.0.1:18100"

// CheckRankedNormalRehearsalSchema is only for the isolated tagged test server.
// The production checkSchema remains strict at its original schema version.
func CheckRankedNormalRehearsalSchema(ctx context.Context, db *pgxpool.Pool) error {
 cfg:=db.Config().ConnConfig
 if os.Getenv("PHARA_RANK_NORMAL_APP_REHEARSAL")!="1"||cfg.Host!="127.0.0.1"||cfg.Database!=rankRehearsalDatabase||len(cfg.Fallbacks)!=0{return errors.New("rank rehearsal database not authorized")}
 var valid bool
 err:=db.QueryRow(ctx,`SELECT current_database()=$1 AND current_schema()='public' AND
 (SELECT count(*) FROM phara_schema_migrations)=68 AND (SELECT max(version) FROM phara_schema_migrations)=$2 AND
 NOT EXISTS(SELECT n FROM generate_series(1,67) n WHERE NOT EXISTS(SELECT 1 FROM phara_schema_migrations m WHERE m.version=n)) AND
 to_regclass('public.phara_tree_rank_fixture') IS NOT NULL AND to_regclass('public.phara_kanban_rank_fixture') IS NOT NULL AND to_regclass('public.phara_kanban_rank_bucket_fixture') IS NOT NULL AND
 (SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='phara_navigation_preferences' AND column_name IN('tab_order','tabs_version'))=2 AND
 (SELECT count(*) FROM pg_trigger WHERE NOT tgisinternal AND tgenabled='O' AND tgname IN('rail_fixture_revision','tree_rank_fixture_folder','tree_rank_fixture_document','kanban_rank_fixture_task','kanban_rank_fixture_status'))=5`,rankRehearsalDatabase,rankRehearsalSentinel).Scan(&valid)
 if err!=nil{return err};if !valid{return errors.New("rank rehearsal sentinel or additive schema unavailable")};return nil
}

// RegisterRankedNormalRehearsal is the exact proposed registration wiring in a
// tagged test-only normal mux. It cannot be enabled by a production runtime
// environment variable: the ordinary production build does not compile it.
func(s *Service) RegisterRankedNormalRehearsal(ctx context.Context,mux *http.ServeMux)error{
 if s.origin!=rankRehearsalOrigin||s.secure{return errors.New("rank rehearsal must use dedicated loopback origin")}
 if e:=CheckRankedNormalRehearsalSchema(ctx,s.db);e!=nil{return e}
 guard:=func(next http.HandlerFunc)http.HandlerFunc{return func(w http.ResponseWriter,r *http.Request){if e:=CheckRankedNormalRehearsalSchema(r.Context(),s.db);e!=nil{respond(w,http.StatusServiceUnavailable,map[string]string{"error":"rank-rehearsal-unavailable"});return};next(w,r)}}
 mux.HandleFunc("GET /api/auth/rank-capabilities",guard(func(w http.ResponseWriter,r *http.Request){a,ok:=s.requireAccount(w,r);if !ok{return};if r.Header.Get("X-Phara-Account")!=strconv.FormatInt(a.ID,10){invalidCredentials(w);return};respond(w,http.StatusOK,struct{Version int `json:"version"`;Rail bool `json:"personalRail"`;TreeSibling bool `json:"treeSibling"`;TreeCross bool `json:"treeCross"`;KanbanSibling bool `json:"kanbanSibling"`;KanbanCross bool `json:"kanbanCross"`}{1,true,true,true,!s.tasksDisabled,!s.tasksDisabled})}))
 mux.HandleFunc("GET /api/auth/navigation/tabs-order",guard(s.readRailOrder))
 mux.HandleFunc("PUT /api/auth/navigation/tabs-order",guard(s.sameOrigin(s.setRailOrder)))
 mux.HandleFunc("GET /api/spaces/{space}/library/tree/order",guard(s.libraryRoute(s.readSiblingRank)))
 mux.HandleFunc("PUT /api/spaces/{space}/library/tree/order",guard(s.sameOrigin(s.libraryRoute(s.moveSiblingRank))))
 mux.HandleFunc("PUT /api/spaces/{space}/library/tree/cross-order",guard(s.sameOrigin(s.libraryRoute(s.moveCrossSiblingRank))))
 if !s.tasksDisabled{
  mux.HandleFunc("GET /api/spaces/{space}/task-board-order",guard(s.libraryRoute(s.readKanbanRank)))
  mux.HandleFunc("PUT /api/spaces/{space}/task-board-order",guard(s.sameOrigin(s.libraryRoute(s.moveKanbanRank))))
  mux.HandleFunc("PUT /api/spaces/{space}/task-board-cross-order",guard(s.sameOrigin(s.libraryRoute(s.moveCrossKanbanRank))))
 }
 return nil
}
