package auth

import (
	"context"

	"github.com/jackc/pgx/v5"
	"phara/internal/quietdelivery"
)

// The internal producer kind is closed and distinct from visible inbox
// label. No caller-supplied source selector enters the ordinary HTTP route.
func(s *Service) lockWorkspaceAlertSourceReview(ctx context.Context,tx pgx.Tx,scope string,event workspaceAlertSourceReview)(quietdelivery.ProspectiveInAppEvent,error){
	if !validWorkspaceAlertSourceReview(event){return quietdelivery.ProspectiveInAppEvent{},errProspectivePolicy}
	switch event.Kind{
	case "":return s.lockWorkspaceCommentAlertSourceReview(ctx,tx,scope,event)
	case workspaceAlertDescriptionKindReview:return s.lockWorkspaceDescriptionAlertSourceReview(ctx,tx,scope,event)
	case workspaceAlertDocumentKindReview:return s.lockWorkspaceDocumentAlertSourceReview(ctx,tx,scope,event)
	default:return quietdelivery.ProspectiveInAppEvent{},errProspectivePolicy
	}
}

// Actual task description notification is unique by task/account for life
// (DO NOTHING on a re-add). The visibility view permits original notification
// only while the current description has an active mention. Task lock
// serializes description/version/mention edits and archive with dispatch.
func(s *Service) lockWorkspaceDescriptionAlertSourceReview(ctx context.Context,tx pgx.Tx,scope string,event workspaceAlertSourceReview)(quietdelivery.ProspectiveInAppEvent,error){
	var zero quietdelivery.ProspectiveInAppEvent
	if event.Source!="task"||event.Kind!=workspaceAlertDescriptionKindReview||!validWorkspaceAlertSourceReview(event)||s.tasksDisabled{return zero,errProspectivePolicy}
	var space,task,version int64
	if e:=tx.QueryRow(ctx,`SELECT t.space_id,n.task_id,n.description_version FROM phara_task_notifications n JOIN phara_tasks t ON t.id=n.task_id WHERE n.id=$1 AND n.account_id=$2 AND n.read_at IS NULL AND n.kind='description-mention'`,event.NotificationID,event.AccountID).Scan(&space,&task,&version);e!=nil||version<=0{return zero,errProspectivePolicy}
	if _,e:=lockLibraryPolicy(ctx,tx,space);e!=nil{return zero,errProspectivePolicy}
	var active bool
	if e:=tx.QueryRow(ctx,`SELECT NOT archived FROM phara_tasks WHERE id=$1 AND space_id=$2 FOR SHARE`,task,space).Scan(&active);e!=nil||!active{return zero,errProspectivePolicy}
	got,e:=lockWorkspaceAlertEvent(ctx,tx,event.AccountID,scope,event.Source,event.NotificationID,s.tasksDisabled)
	if e!=nil||got.CreatedAtMicros!=event.CreatedAt.UnixMicro(){return zero,errProspectivePolicy}
	// Exact original source/version row plus current active mention. The
	// current active mention can legitimately be carried to a new version.
	if e=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM phara_task_notifications n JOIN phara_task_description_mentions m ON m.task_id=n.task_id AND m.account_id=n.account_id AND m.active WHERE n.id=$1 AND n.account_id=$2 AND n.task_id=$3 AND n.description_version=$4 AND n.kind='description-mention' AND n.read_at IS NULL)`,event.NotificationID,event.AccountID,task,version).Scan(&active);e!=nil||!active{return zero,errProspectivePolicy}
	return got,nil
}

// Document person notifications are unique by document/account. A current
// published version (including coalesced collaborative update) must contain
// the recipient. Lock actual document after space/team locks, matching the
// existing publication/change modes and preventing stale version checks.
func(s *Service) lockWorkspaceDocumentAlertSourceReview(ctx context.Context,tx pgx.Tx,scope string,event workspaceAlertSourceReview)(quietdelivery.ProspectiveInAppEvent,error){
	var zero quietdelivery.ProspectiveInAppEvent
	if event.Source!="document"||event.Kind!=workspaceAlertDocumentKindReview||!validWorkspaceAlertSourceReview(event){return zero,errProspectivePolicy}
	var space,doc,originalVersion int64
	if e:=tx.QueryRow(ctx,`SELECT d.space_id,n.document_id,n.publication_version FROM phara_document_person_notifications n JOIN phara_documents d ON d.id=n.document_id WHERE n.id=$1 AND n.account_id=$2 AND n.read_at IS NULL`,event.NotificationID,event.AccountID).Scan(&space,&doc,&originalVersion);e!=nil||originalVersion<=0{return zero,errProspectivePolicy}
	if _,e:=lockLibraryPolicy(ctx,tx,space);e!=nil{return zero,errProspectivePolicy}
	var currentVersion int64
	if e:=tx.QueryRow(ctx,`SELECT version FROM phara_documents WHERE id=$1 AND space_id=$2 FOR SHARE`,doc,space).Scan(&currentVersion);e!=nil||currentVersion<=0{return zero,errProspectivePolicy}
	got,e:=lockWorkspaceAlertEvent(ctx,tx,event.AccountID,scope,event.Source,event.NotificationID,s.tasksDisabled)
	if e!=nil||got.CreatedAtMicros!=event.CreatedAt.UnixMicro(){return zero,errProspectivePolicy}
	var active bool
	if e=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM phara_document_person_notifications n JOIN phara_document_person_mentions m ON m.document_id=n.document_id AND m.account_id=n.account_id AND m.version=$5 WHERE n.id=$1 AND n.account_id=$2 AND n.document_id=$3 AND n.publication_version=$4 AND n.read_at IS NULL)`,event.NotificationID,event.AccountID,doc,originalVersion,currentVersion).Scan(&active);e!=nil||!active{return zero,errProspectivePolicy}
	return got,nil
}
