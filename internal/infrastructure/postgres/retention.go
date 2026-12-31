// 保留、清理与恢复边界：统一锁序下复核 hold／在途写／获准窗口，只追加墓碑并逐次验票据与租约。
// 不执行正式空库初始化、回填或角色重授；未冻结的保留窗口不设线上默认。
package postgres

import (
	"context"
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// 保留原因、清理状态与四条状态轴的已登记取值；不另造枚举。
const (
	holdInFlight  = "IN_FLIGHT"
	holdRecovery  = "RECOVERY"
	holdLegal     = "LEGAL"
	holdAudit     = "AUDIT"
	eventIntended = "INTENDED"
	eventDeleted  = "DELETED"
	eventUnknown  = "UNKNOWN"
	eventRejected = "REJECTED"
	holdActive    = "ACTIVE"
	holdReleased  = "RELEASED"
)

var (
	errCleanupIncomplete = errors.New("清理决定引用或原清理命令键不完整")
	errWindowUnapproved  = errors.New("保留窗口未获批准")
	errEvidenceMissing   = errors.New("缺可信回收证据引用")
)

// 清理门禁与墓碑登记语句；每条都带作用域组合键，不以空对象列表作安全证据。
const (
	sqlCountActiveHolds = `SELECT count(*) FROM artifact.retention_hold
 WHERE tenant_id = $1 AND environment_ref = $2 AND subject_ref = $3 AND state = 'ACTIVE'`

	sqlCountInFlight = `SELECT
 (SELECT count(*) FROM artifact.upload_part WHERE tenant_id = $1
  AND environment_ref = $2 AND state IN ('PENDING', 'INTENT', 'UNKNOWN'))
 + (SELECT count(*) FROM artifact.storage_reservation WHERE tenant_id = $1
  AND environment_ref = $2 AND state IN ('RESERVED', 'UNKNOWN'))`

	sqlInsertRetentionHold = `INSERT INTO artifact.retention_hold
 (tenant_id, environment_ref, hold_id, subject_ref, kind, decision_ref, state)
 VALUES ($1, $2, $3, $4, $5, $6, $7)`

	sqlInsertRetentionEvent = `INSERT INTO artifact.retention_event
 (tenant_id, environment_ref, event_id, object_or_version_ref, decision_ref,
  operation_key, state, evidence_ref)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
 ON CONFLICT (tenant_id, environment_ref, operation_key) DO NOTHING
 RETURNING state`

	sqlSelectEventState = `SELECT state FROM artifact.retention_event
 WHERE tenant_id = $1 AND environment_ref = $2 AND operation_key = $3`

	// 票据按当前时点、绝对截止、激活 hold 与墓碑逐次验权；恢复出现旧票据也不复活。
	sqlCountUsableTicket = `SELECT count(*) FROM artifact.access_ticket t
 WHERE t.tenant_id = $1 AND t.environment_ref = $2 AND t.ticket_id = $3
 AND t.expires_at > now()
 AND NOT EXISTS (SELECT 1 FROM artifact.retention_hold h
  WHERE h.tenant_id = t.tenant_id AND h.environment_ref = t.environment_ref
  AND h.subject_ref = t.version_id::text AND h.state = 'ACTIVE')
 AND NOT EXISTS (SELECT 1 FROM artifact.retention_event e
  WHERE e.tenant_id = t.tenant_id AND e.environment_ref = t.environment_ref
  AND e.object_or_version_ref = t.version_id::text
  AND e.state IN ('DELETED', 'REJECTED'))`

	// 租约按绝对截止、操作状态与已关闭围栏复核；恢复后旧租约不获写资格。
	sqlCountUsableLease = `SELECT count(*) FROM artifact.artifact_operation o
 WHERE o.tenant_id = $1 AND o.environment_ref = $2 AND o.operation_id = $3
 AND o.lease_expires_at > now() AND o.status IN ('ACCEPTED', 'VERIFYING')
 AND NOT EXISTS (SELECT 1 FROM artifact.execution_fence f
  WHERE f.tenant_id = o.tenant_id AND f.environment_ref = o.environment_ref
  AND f.fence_state = 'CLOSED')`
)

// CleanupRequest 是治理给出的清理决定引用与获准窗口；空对象列表只是输入，不是安全证据。
type CleanupRequest struct {
	Scope              domain.Scope
	EventID            string
	ObjectOrVersionRef string
	DecisionRef        string
	OperationKey       string
	EvidenceRef        string
	WindowApproved     bool
	ObjectListEmpty    bool
}

// CleanupDecision 只给可否清理与已登记状态，不生成物理删除结果。
type CleanupDecision struct {
	Allowed bool
	State   string
}

// RegisterHold 由治理给定决定引用登记 ACTIVE hold；运行角色不得自行解除。
func RegisterHold(ctx context.Context, ex Executor, scope domain.Scope, holdID, subjectRef,
	kind, decisionRef string) error {
	if !scope.Valid() || holdID == "" || subjectRef == "" || decisionRef == "" {
		return specconst.Wrap(specconst.Invalid, errCleanupIncomplete)
	}
	if kind != holdInFlight && kind != holdRecovery && kind != "ACCEPTANCE" &&
		kind != holdLegal && kind != holdAudit {
		return specconst.Wrap(specconst.Invalid, errCleanupIncomplete)
	}
	_, err := ex.Exec(ctx, sqlInsertRetentionHold, scope.TenantID, scope.EnvironmentRef,
		holdID, subjectRef, kind, decisionRef, holdActive)
	if err != nil {
		return specconst.Wrap(specconst.Internal, err)
	}
	return nil
}

// PlanCleanup 复核 active hold、在途写与获准窗口后登记 INTENDED／REJECTED 墓碑事实。
func PlanCleanup(ctx context.Context, ex Executor, req CleanupRequest) (CleanupDecision, error) {
	if err := validateCleanup(req); err != nil {
		return CleanupDecision{}, err
	}
	var holds, inFlight int
	err := ex.QueryRow(ctx, sqlCountActiveHolds, req.Scope.TenantID, req.Scope.EnvironmentRef,
		req.ObjectOrVersionRef).Scan(&holds)
	if err != nil {
		return CleanupDecision{}, specconst.Wrap(specconst.DatabaseDown, err)
	}
	if err = ex.QueryRow(ctx, sqlCountInFlight, req.Scope.TenantID,
		req.Scope.EnvironmentRef).Scan(&inFlight); err != nil {
		return CleanupDecision{}, specconst.Wrap(specconst.DatabaseDown, err)
	}
	if !req.WindowApproved {
		return CleanupDecision{}, specconst.Wrap(specconst.PolicyDown, errWindowUnapproved)
	}
	state := eventIntended
	if holds != 0 || inFlight != 0 || !req.ObjectListEmpty {
		state = eventRejected
	}
	if err = registerEvent(ctx, ex, req, state); err != nil {
		return CleanupDecision{}, err
	}
	return CleanupDecision{Allowed: state == eventIntended, State: state}, nil
}

// registerEvent 只追加不可改；同原清理命令键重放按原键查证，不新建墓碑。
func registerEvent(ctx context.Context, ex Executor, req CleanupRequest, state string) error {
	var recorded string
	err := ex.QueryRow(ctx, sqlInsertRetentionEvent, req.Scope.TenantID,
		req.Scope.EnvironmentRef, req.EventID, req.ObjectOrVersionRef, req.DecisionRef,
		req.OperationKey, state, req.EvidenceRef).Scan(&recorded)
	if err == nil {
		return nil
	}
	var existing string
	err = ex.QueryRow(ctx, sqlSelectEventState, req.Scope.TenantID,
		req.Scope.EnvironmentRef, req.OperationKey).Scan(&existing)
	if err != nil {
		return specconst.Wrap(specconst.DatabaseDown, err)
	}
	if existing != state {
		return specconst.Wrap(specconst.ConflictState, errCleanupIncomplete)
	}
	return nil
}

// TicketUsable 每次按当前时点复核票据；过期、撤权或已有墓碑一律 false，不因恢复复活。
func TicketUsable(ctx context.Context, ex Executor, scope domain.Scope, ticketID string) (bool, error) {
	var count int
	err := ex.QueryRow(ctx, sqlCountUsableTicket, scope.TenantID, scope.EnvironmentRef,
		ticketID).Scan(&count)
	if err != nil {
		return false, specconst.Wrap(specconst.DatabaseDown, err)
	}
	return count == 1, nil
}

// LeaseUsable 每次按绝对截止与已关闭围栏复核租约；旧租约不获写资格。
func LeaseUsable(ctx context.Context, ex Executor, scope domain.Scope, operationID string) (bool, error) {
	var count int
	err := ex.QueryRow(ctx, sqlCountUsableLease, scope.TenantID, scope.EnvironmentRef,
		operationID).Scan(&count)
	if err != nil {
		return false, specconst.Wrap(specconst.DatabaseDown, err)
	}
	return count == 1, nil
}

// validateCleanup 复核作用域、决定引用、原键与证据；缺一即失败关闭，不以空列表推断安全。
func validateCleanup(req CleanupRequest) error {
	if !req.Scope.Valid() || req.EventID == "" || req.ObjectOrVersionRef == "" ||
		req.DecisionRef == "" || req.OperationKey == "" {
		return specconst.Wrap(specconst.Invalid, errCleanupIncomplete)
	}
	if req.EvidenceRef == "" {
		return specconst.Wrap(specconst.PolicyDown, errEvidenceMissing)
	}
	return nil
}
