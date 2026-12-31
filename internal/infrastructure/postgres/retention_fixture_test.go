// 3.4 隔离空库正反例：真实角色越权门禁、清理不以空列表作证据、永久防重墓碑与恢复边界。
package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"

	"github.com/jackc/pgx/v5"
)

const (
	fixtureEventID           = "ffffffff-ffff-ffff-ffff-ffffffffffff"
	fixtureHoldID            = "10101010-1010-1010-1010-101010101010"
	fixtureExpiryPast        = -time.Hour
	fixtureUpdateReservation = `UPDATE artifact.storage_reservation
 SET state = 'COMMITTED', updated_at = now()
 WHERE tenant_id = $1 AND environment_ref = $2 AND submission_id = $3`
	fixtureUpdateOldLease = `UPDATE artifact.artifact_operation
 SET status = 'VERIFYING', lease_expires_at = $4, updated_at = now()
 WHERE tenant_id = $1 AND environment_ref = $2 AND operation_id = $3`
	// 显式给出过去签发时点，构造「签发时有效、当前已过期」的旧票据，不改 DDL 或 CHECK。
	fixtureInsertExpiredTicket = `INSERT INTO artifact.access_ticket
 (tenant_id, environment_ref, ticket_id, employee_ref, device_ref, artifact_id,
  version_id, digest, action, ticket_key_ref, request_digest, issued_at, expires_at)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`
)

func contentCleanupRequest(scope domain.Scope) CleanupRequest {
	return CleanupRequest{Scope: scope, EventID: fixtureEventID,
		ObjectOrVersionRef: fixtureVersionID, DecisionRef: "fixture-decision",
		OperationKey: "fixture-operation-key", EvidenceRef: "fixture-evidence",
		WindowApproved: true, ObjectListEmpty: true}
}

func TestFixtureRoleGateRejectsPrivilegedIsolatedRole(t *testing.T) {
	conn := connectFixture(t)
	gate, err := NewRoleGate(roleSchemaArtifact)
	if err != nil {
		t.Fatalf("门禁构造失败: %v", err)
	}
	// 隔离夹具用 postgres 超管起库；门禁须拒绝启动，且本夹具不重授角色。
	requireFaultCode(t, gate.Check(context.Background(), conn), specconst.PolicyDown)
}

func TestFixtureCleanupBoundary(t *testing.T) {
	conn := connectFixture(t)
	t.Run("反向_空对象列表不作安全证据", func(t *testing.T) {
		scope := contentScope("cleanup-hold")
		seedContentScope(t, conn, scope, domain.StorageKindObject)
		tx := beginFixture(t, conn)
		if err := RegisterHold(context.Background(), tx, scope, fixtureHoldID,
			fixtureVersionID, holdLegal, "fixture-hold-decision"); err != nil {
			t.Fatalf("登记保留限制失败: %v", err)
		}
		decision, err := PlanCleanup(context.Background(), tx, contentCleanupRequest(scope))
		if err != nil || decision.Allowed || decision.State != eventRejected {
			t.Fatalf("激活 hold 下不得以空列表放行: %+v err=%v", decision, err)
		}
		if n := countRows(t, tx, "retention_event", scope.TenantID); n != 1 {
			t.Fatalf("拒绝须留只追加墓碑: 行数=%d", n)
		}
	})
	t.Run("反向_在途写不作安全证据", func(t *testing.T) {
		scope := contentScope("cleanup-inflight")
		seedContentScope(t, conn, scope, domain.StorageKindObject)
		tx := beginFixture(t, conn)
		decision, err := PlanCleanup(context.Background(), tx, contentCleanupRequest(scope))
		if err != nil || decision.Allowed || decision.State != eventRejected {
			t.Fatalf("在途段与预占下不得放行: %+v err=%v", decision, err)
		}
	})
	t.Run("正向_清理意图与永久防重墓碑", func(t *testing.T) {
		scope := contentScope("cleanup-intended")
		seedContentScope(t, conn, scope, domain.StorageKindObject)
		reg := stubRegistrar(t, false, &stubWriter{outcome: contentOutcome(domain.StorageKindObject)},
			&stubReader{}, &stubKeys{refs: contentRefs()})
		state, err := reg.RegisterContent(context.Background(), conn,
			contentFact(scope, domain.StorageKindObject))
		if err != nil || state != domain.PartVerified {
			t.Fatalf("先完成已验证段事实: state=%s err=%v", state, err)
		}
		tx := beginFixture(t, conn)
		if _, err = tx.Exec(context.Background(), fixtureUpdateReservation, scope.TenantID,
			scope.EnvironmentRef, fixtureSubmissionID); err != nil {
			t.Fatalf("关闭在途预占失败: %v", err)
		}
		decision, err := PlanCleanup(context.Background(), tx, contentCleanupRequest(scope))
		if err != nil || !decision.Allowed || decision.State != eventIntended {
			t.Fatalf("清理意图登记失败: %+v err=%v", decision, err)
		}
		again, err := PlanCleanup(context.Background(), tx, contentCleanupRequest(scope))
		if err != nil || again.State != eventIntended {
			t.Fatalf("同原键重放须按原墓碑查证: %+v err=%v", again, err)
		}
		if n := countRows(t, tx, "retention_event", scope.TenantID); n != 1 {
			t.Fatalf("永久防重墓碑不得重复: 行数=%d", n)
		}
	})
}

func TestFixtureRecoveryDoesNotReviveCredentials(t *testing.T) {
	conn := connectFixture(t)
	scope := contentScope("recovery")
	seedContentScope(t, conn, scope, domain.StorageKindObject)
	tx := beginFixture(t, conn)
	seedArtifactVersionWithFacts(t, tx, scope)
	_, err := tx.Exec(context.Background(), fixtureInsertExpiredTicket,
		ticketExpiredArgs(scope)...)
	if err != nil {
		t.Fatalf("登记过期票据失败: %v", err)
	}
	_, err = tx.Exec(context.Background(), fixtureUpdateOldLease, scope.TenantID,
		scope.EnvironmentRef, fixtureOperationID, time.Now().Add(fixtureExpiryPast))
	if err != nil {
		t.Fatalf("登记过期租约失败: %v", err)
	}
	usable, err := TicketUsable(context.Background(), tx, scope, fixtureTicketID)
	if err != nil || usable {
		t.Fatalf("恢复后旧票据不得复活: usable=%v err=%v", usable, err)
	}
	usable, err = LeaseUsable(context.Background(), tx, scope, fixtureOperationID)
	if err != nil || usable {
		t.Fatalf("恢复后旧租约不得复活: usable=%v err=%v", usable, err)
	}
}

// seedArtifactVersionWithFacts 只登记确切版本（逻辑成果已由 seedContentScope 提交），供票据 FK 使用。
func seedArtifactVersionWithFacts(t *testing.T, tx pgx.Tx, scope domain.Scope) {
	t.Helper()
	_, err := tx.Exec(context.Background(), sqlInsertArtifactVersion, scope.TenantID,
		scope.EnvironmentRef, fixtureVersionID, fixtureArtifactID, fixtureSubmissionID,
		domain.ManifestFirstSlot, fixtureDigestA, int64(fixturePartBytes),
		"application/json", "fixture-version", contentLocatorRef)
	if err != nil {
		t.Fatalf("登记确切版本失败: %v", err)
	}
}

func ticketExpiredArgs(scope domain.Scope) []any {
	args := ticketArgs(scope)
	args[11] = time.Now().Add(2 * fixtureExpiryPast)
	return append(args, time.Now().Add(fixtureExpiryPast))
}
