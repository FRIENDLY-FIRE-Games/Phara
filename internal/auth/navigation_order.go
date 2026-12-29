package auth

import (
 "context"
 "errors"
 "net/http"
 "slices"
 "strconv"

 "github.com/jackc/pgx/v5"
)

// Dormant adapter. Do not mount these handlers until the additive navigation
// migration and capability are separately reviewed and installed. Current
// registerNavigation and the legacy GET/PUT remain unchanged.
type railOrderState struct {
 VisibleTabs []string `json:"visibleTabs"`
 TabOrder []string `json:"tabOrder"`
 TabsVersion int64 `json:"tabsVersion"`
}
type railOrderAnchor struct { Key string `json:"key"`; Side string `json:"side"` }
type railOrderCommand struct { ExpectedVersion int64 `json:"expectedVersion"`; Source string `json:"source"`; Anchor railOrderAnchor `json:"anchor"` }
const railMaxVersion int64 = 9007199254740991
func knownRailOrder(order []string) bool {
 if len(order)!=len(defaultSidebarTabs) {return false}; for _,key:=range defaultSidebarTabs {if !slices.Contains(order,key){return false}};return true
}
func railState(row pgx.Row) (railOrderState,error) {
 var p railOrderState
 err:=row.Scan(&p.VisibleTabs,&p.TabOrder,&p.TabsVersion)
 if err==nil {
  p.VisibleTabs=normalizeSidebarTabs(p.VisibleTabs)
  if !knownRailOrder(p.TabOrder)||p.TabsVersion<1||p.TabsVersion>railMaxVersion {return railOrderState{},errors.New("invalid rail order")}
 }
 return p,err
}
func (s *Service) readRailOrder(w http.ResponseWriter,r *http.Request){
 a,ok:=s.requireAccount(w,r);if !ok{return};if r.Header.Get("X-Phara-Account")!=strconv.FormatInt(a.ID,10){invalidCredentials(w);return}
 p,err:=railState(s.db.QueryRow(r.Context(),`SELECT visible_tabs,tab_order,tabs_version FROM phara_navigation_preferences WHERE account_id=$1`,a.ID))
 if errors.Is(err,pgx.ErrNoRows){p=railOrderState{VisibleTabs:slices.Clone(defaultSidebarTabs),TabOrder:slices.Clone(defaultSidebarTabs),TabsVersion:1};err=nil}
 if err!=nil{internalError(w,err);return};respond(w,http.StatusOK,p)
}
func reorderRail(p railOrderState,c railOrderCommand,tasksAvailable bool)([]string,bool){
 visible:=func(k string)bool{return slices.Contains(defaultSidebarTabs,k)&&slices.Contains(p.VisibleTabs,k)&&(k!="tasks"||tasksAvailable)}
 if c.Source==c.Anchor.Key||!visible(c.Source)||!visible(c.Anchor.Key)||(c.Anchor.Side!="before"&&c.Anchor.Side!="after"){return nil,false}
 selected:=make([]string,0,len(p.TabOrder));for _,key:=range p.TabOrder {if visible(key)&&key!=c.Source {if key==c.Anchor.Key&&c.Anchor.Side=="before"{selected=append(selected,c.Source)};selected=append(selected,key);if key==c.Anchor.Key&&c.Anchor.Side=="after"{selected=append(selected,c.Source)}}}
 order:=slices.Clone(p.TabOrder);i:=0;for pos,key:=range order {if visible(key){order[pos]=selected[i];i++}}
 return order,true
}
func (s *Service) setRailOrder(w http.ResponseWriter,r *http.Request){
 a,ok:=s.requireAccount(w,r);if !ok{return};if r.Header.Get("X-Phara-Account")!=strconv.FormatInt(a.ID,10){invalidCredentials(w);return};var c railOrderCommand
 if !readRequest(w,r,&c){return};fail:=func(code int){respond(w,code,map[string]string{"error":"navigation-order"})}
 if c.ExpectedVersion<1||c.ExpectedVersion>railMaxVersion||!slices.Contains(defaultSidebarTabs,c.Source)||!slices.Contains(defaultSidebarTabs,c.Anchor.Key)||c.Source==c.Anchor.Key||(c.Anchor.Side!="before"&&c.Anchor.Side!="after"){fail(http.StatusBadRequest);return}
 ctx:=r.Context();tx,err:=s.db.Begin(ctx);if err!=nil{internalError(w,err);return};defer tx.Rollback(context.Background())
 // Session and account binding are rechecked under this transaction. No
 // caller-provided identity, feature or visibility is accepted.
 actor,err:=s.querySession(r,tx);if errors.Is(err,pgx.ErrNoRows)||err==nil&&actor.ID!=a.ID{invalidCredentials(w);return};if err!=nil{internalError(w,err);return}
 if _,err=tx.Exec(ctx,`INSERT INTO phara_navigation_preferences(account_id) VALUES($1) ON CONFLICT DO NOTHING`,a.ID);err!=nil{internalError(w,err);return}
 p,err:=railState(tx.QueryRow(ctx,`SELECT visible_tabs,tab_order,tabs_version FROM phara_navigation_preferences WHERE account_id=$1 FOR UPDATE`,a.ID));if err!=nil{internalError(w,err);return}
 if p.TabsVersion!=c.ExpectedVersion{fail(http.StatusConflict);return}
 order,valid:=reorderRail(p,c,!s.tasksDisabled);if !valid{fail(http.StatusBadRequest);return}
 if !slices.Equal(order,p.TabOrder){
  if p.TabsVersion==railMaxVersion{fail(http.StatusConflict);return}
  // The staged migration's revision trigger increments the version; verify
  // exact ACK before committing, fail closed if trigger is missing.
  next,err:=railState(tx.QueryRow(ctx,`UPDATE phara_navigation_preferences SET tab_order=$2 WHERE account_id=$1 RETURNING visible_tabs,tab_order,tabs_version`,a.ID,order))
  if err!=nil{internalError(w,err);return};if next.TabsVersion!=p.TabsVersion+1||!slices.Equal(order,next.TabOrder){internalError(w,errors.New("rail order migration unavailable"));return};p=next
 }
 if err:=tx.Commit(ctx);err!=nil{internalError(w,err);return};respond(w,http.StatusOK,p)
}
