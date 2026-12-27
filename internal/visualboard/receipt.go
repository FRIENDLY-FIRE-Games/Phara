package visualboard

// StructuralReceipt is a server-side durable receipt draft. It records only
// stable IDs/revisions, not source-private references or an old rendered view.
// A future SQL adapter inserts it atomically with the mutation and event seq.
type StructuralReceipt struct {
	Key         OperationKey   `json:"-"`
	RequestHash RequestHash    `json:"-"`
	Seq         int64          `json:"-"`
	Targets     []TargetResult `json:"-"`
}

type ResultAction string

const (
	Created ResultAction = "created"
	Updated ResultAction = "updated"
	Deleted ResultAction = "deleted"
)

type TargetResult struct {
	ID       ID           `json:"id"`
	Revision int64        `json:"revision"`
	Action   ResultAction `json:"action"`
}

type StructuralAck struct {
	OpID       ID             `json:"opId"`
	Generation int64          `json:"generation"`
	Seq        int64          `json:"seq"`
	Targets    []TargetResult `json:"targets"`
}

// ReplayStructuralReceipt runs after locking and reading CURRENT board policy
// and live workspace authorization. Do not validate touched versions again:
// an already committed operation has itself advanced those versions. No stale
// generation or revoked editor can retrieve a receipt. The request digest is
// recomputed by the server from the canonical validated request, not trusted
// from the client. A database miss is not represented by this function.
func ReplayStructuralReceipt(board Board, viewer Viewer, policy Policy, op OperationIdentity, digest RequestHash, receipt StructuralReceipt) (StructuralAck, error) {
	if Permissions(board, viewer, policy)&Edit == 0 {
		return StructuralAck{}, ErrForbidden
	}
	if op.Protocol != SchemaVersion || op.BoardID != board.ID || !op.ClientID.Valid() || !op.OpID.Valid() || op.BaseSeq < 0 {
		return StructuralAck{}, ErrInvalid
	}
	if op.Generation != board.Generation || op.BaseSeq > board.Revision {
		return StructuralAck{}, ErrConflict
	}
	key := OperationKey{AccountID: viewer.AccountID, BoardID: board.ID, Generation: board.Generation, OpID: op.OpID}
	if err := Retry(key, receipt.Key, digest, receipt.RequestHash); err != nil {
		return StructuralAck{}, err
	}
	if receipt.Seq <= op.BaseSeq || receipt.Seq > board.Revision || len(receipt.Targets) == 0 || len(receipt.Targets) > MaxOperationTargets {
		return StructuralAck{}, ErrInvalid
	}
	seen := make(map[ID]bool, len(receipt.Targets))
	for _, target := range receipt.Targets {
		if !target.ID.Valid() || target.Revision <= 0 || seen[target.ID] || (target.Action != Created && target.Action != Updated && target.Action != Deleted) {
			return StructuralAck{}, ErrInvalid
		}
		seen[target.ID] = true
	}
	return StructuralAck{OpID: op.OpID, Generation: board.Generation, Seq: receipt.Seq, Targets: append([]TargetResult(nil), receipt.Targets...)}, nil
}
