package auth

import (
 "context"
 _ "embed"
 "errors"
 "net/http"
 "strconv"

 "github.com/jackc/pgx/v5"
 "github.com/jackc/pgx/v5/pgxpool"
)

//go:embed rank_schema_guard.sql
var rankSchemaGuard string

// CheckRankedSchema executes the reviewed fixed catalog checks in a read-only
// transaction. Migration and recovery privileges are never modified at runtime.
// Rank routes require the exact M068 ledger, owner-only rank ACLs, exact
// function bodies/metadata and trigger attachments, and required rank columns.
func CheckRankedSchema(ctx context.Context, db *pgxpool.Pool) error {
 return pgx.BeginTxFunc(ctx,db,pgx.TxOptions{AccessMode:pgx.ReadOnly, IsoLevel:pgx.RepeatableRead},func(tx pgx.Tx)error{
  var normal bool
  if err:=tx.QueryRow(ctx,`SELECT current_schema()='public'`).Scan(&normal);err!=nil||!normal{return errors.New("rank schema requires public application schema")}
  guard,guardErr:=rankGuardForCurrentSchema(ctx,tx);if guardErr!=nil{return guardErr}
  if _,err:=tx.Exec(ctx,`SET LOCAL search_path=pg_catalog`);err!=nil{return errors.New("rank catalog context unavailable")}
  if _,err:=tx.Exec(ctx,guard);err!=nil{return errors.New("rank schema68 catalog or ACL unavailable")}
  return nil
 })
}

// RegisterRankedOrder is called only by ordinary startup with the explicitly
// enabled server capability after exact migration and admission. No local UI
// setting or request can register the routes. Every request revalidates the
// bound account and catalog; existing service/domain handlers retain ACL,
// same-origin checks, exact CAS and task workflow authority.
func(s *Service) RegisterRankedOrder(ctx context.Context,mux *http.ServeMux)error{
 if err:=CheckRankedSchema(ctx,s.db);err!=nil{return err}
 guard:=func(next http.HandlerFunc)http.HandlerFunc{return func(w http.ResponseWriter,r *http.Request){
  a,ok:=s.requireAccount(w,r);if !ok{return};if r.Header.Get("X-Phara-Account")!=strconv.FormatInt(a.ID,10){invalidCredentials(w);return}
  if err:=CheckRankedSchema(r.Context(),s.db);err!=nil{respond(w,http.StatusServiceUnavailable,map[string]string{"error":"rank-unavailable"});return};next(w,r)
 }}
 mux.HandleFunc("GET /api/auth/rank-capabilities",guard(func(w http.ResponseWriter,r *http.Request){respond(w,http.StatusOK,struct{Version int `json:"version"`;Rail bool `json:"personalRail"`;TreeSibling bool `json:"treeSibling"`;TreeCross bool `json:"treeCross"`;KanbanSibling bool `json:"kanbanSibling"`;KanbanCross bool `json:"kanbanCross"`}{1,true,true,true,!s.tasksDisabled,!s.tasksDisabled})}))
 mux.HandleFunc("GET /api/auth/navigation/tabs-order",guard(s.readRailOrder))
 mux.HandleFunc("PUT /api/auth/navigation/tabs-order",s.sameOrigin(guard(s.setRailOrder)))
 mux.HandleFunc("GET /api/spaces/{space}/library/tree/order",guard(s.libraryRoute(s.readSiblingRank)))
 mux.HandleFunc("PUT /api/spaces/{space}/library/tree/order",s.sameOrigin(guard(s.libraryRoute(s.moveSiblingRank))))
 mux.HandleFunc("PUT /api/spaces/{space}/library/tree/cross-order",s.sameOrigin(guard(s.libraryRoute(s.moveCrossSiblingRank))))
 if !s.tasksDisabled{
  mux.HandleFunc("GET /api/spaces/{space}/task-board-order",guard(s.libraryRoute(s.readKanbanRank)))
  mux.HandleFunc("PUT /api/spaces/{space}/task-board-order",s.sameOrigin(guard(s.libraryRoute(s.moveKanbanRank))))
  mux.HandleFunc("PUT /api/spaces/{space}/task-board-cross-order",s.sameOrigin(guard(s.libraryRoute(s.moveCrossKanbanRank))))
 }
 return nil
}
