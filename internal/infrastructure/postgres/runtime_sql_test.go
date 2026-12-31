// 隔离 PostgreSQL 空库正反例夹具：只在 ARTIFACT_TEST_DSN 指向的隔离库运行，不建表、不授权、不回填。
// 每个 t.Run 独占同一连接上的事务并回滚，隔离库不残留业务行。
package postgres

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 夹具固定值只用于隔离空库正反例，不是线上受众／动作／阈值实际值。
const (
	fixtureDSNVar         = "ARTIFACT_TEST_DSN"
	fixtureTableCount     = 17
	fixtureTenant         = "fixture-tenant"
	fixtureOtherTenant    = "fixture-other-tenant"
	fixtureEnvironment    = "fixture-env"
	fixtureOtherEnv       = "fixture-other-env"
	fixtureQuotaScope     = "fixture-quota"
	fixtureFenceID        = "11111111-1111-1111-1111-111111111111"
	fixtureOtherFenceID   = "22222222-2222-2222-2222-222222222222"
	fixtureSubmissionID   = "33333333-3333-3333-3333-333333333333"
	fixtureOtherBatchID   = "44444444-4444-4444-4444-444444444444"
	fixtureUploadID       = "55555555-5555-5555-5555-555555555555"
	fixtureOperationID    = "66666666-6666-6666-6666-666666666666"
	fixtureSecondOpID     = "77777777-7777-7777-7777-777777777777"
	fixtureProofID        = "88888888-8888-8888-8888-888888888888"
	fixtureArtifactID     = "99999999-9999-9999-9999-999999999999"
	fixtureVersionID      = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	fixtureTicketID       = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	fixtureCommandKind    = "SUBMIT"
	fixtureCaller         = "fixture-caller"
	fixtureOtherCaller    = "fixture-other-caller"
	fixtureKey            = submissionKeyPrefix + "fixture"
	fixtureRawKey         = submissionKeyPrefix + "fixture-raw"
	pgCheckViolation      = "23514"
	pgForeignKeyViolation = "23503"
	fixtureQuotaBytes     = 1 << 20
	fixtureQuotaItems     = 100
	fixturePartBytes      = 8
)

var (
	fixtureDigestA    = domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength)
	fixtureDigestB    = domain.DigestPrefix + strings.Repeat("b", domain.DigestHexLength)
	fixtureZeroDigest = domain.DigestPrefix + strings.Repeat("0", domain.DigestHexLength)
)

// connectFixture 复核夹具加载的是同一份 schema.sql 的 17 张表，缺 DSN 时明确跳过。
func connectFixture(t *testing.T) *pgx.Conn {
	t.Helper()
	dsn := os.Getenv(fixtureDSNVar)
	if dsn == "" {
		t.Skipf("未配置 %s，隔离空库正反例跳过", fixtureDSNVar)
	}
	conn, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatalf("连接隔离空库失败: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	var tables int
	err = conn.QueryRow(context.Background(), `SELECT count(*) FROM pg_catalog.pg_class c
 JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
 WHERE n.nspname = 'artifact' AND c.relkind = 'r'`).Scan(&tables)
	if err != nil || tables != fixtureTableCount {
		t.Fatalf("夹具须加载同一份 schema.sql：tables=%d err=%v", tables, err)
	}
	return conn
}

// beginFixture 每个正反例独占单连接事务，结束一律回滚，不跨角色连接提交。
func beginFixture(t *testing.T, conn *pgx.Conn) pgx.Tx {
	t.Helper()
	tx, err := conn.Begin(context.Background())
	if err != nil {
		t.Fatalf("开启单连接事务失败: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
}

func fixtureScope() domain.Scope {
	return domain.Scope{TenantID: fixtureTenant, EnvironmentRef: fixtureEnvironment}
}

func fixtureFence(scope domain.Scope) FenceFact {
	return FenceFact{Scope: scope, FenceID: fixtureFenceID, TaskID: "task", AttemptID: "attempt",
		SourceKind: sourceWorkflow, Purpose: purposeRelease, SourceExec: "run", Epoch: 1, State: "OPEN"}
}

func fixtureBatch(scope domain.Scope) BatchFact {
	return BatchFact{Scope: scope, SubmissionID: fixtureSubmissionID, FenceID: fixtureFenceID,
		TaskID: "task", AttemptID: "attempt", SourceKind: sourceWorkflow, Purpose: purposeRelease,
		SourceExec: "run", Epoch: 1, SubmitterRef: "svc", EmployeeRef: "emp", HolderRef: "holder",
		ConfigRef: "cfg", PolicyRef: "pol", QuotaScopeRef: fixtureQuotaScope,
		SubmissionKey: fixtureKey, ManifestDigest: fixtureDigestA, RequestDigest: fixtureDigestB,
		Deadline: time.Now().Add(time.Hour)}
}

func fixtureItem(scope domain.Scope) ItemFact {
	return ItemFact{Scope: scope, SubmissionID: fixtureSubmissionID, Slot: domain.ManifestFirstSlot,
		UploadID: fixtureUploadID, DisplayName: "fixture-name", MediaType: "application/json",
		Role: "ROOT_RESULT", SizeBytes: fixturePartBytes, ContentDigest: fixtureDigestA,
		StorageKind: domain.StorageKindInline, PartSizeBytes: fixturePartBytes,
		PartCount: 1, SourceDigest: fixtureDigestB}
}

func fixturePart(scope domain.Scope) PartFact {
	return PartFact{Scope: scope, SubmissionID: fixtureSubmissionID, UploadID: fixtureUploadID,
		PartNo: domain.ManifestFirstSlot, StorageKind: domain.StorageKindInline,
		State: domain.PartPending, ExpectedSizeBytes: fixturePartBytes, PlainDigest: fixtureDigestA}
}

func fixtureCommand(scope domain.Scope) CommandFact {
	return CommandFact{Scope: scope, OperationID: fixtureOperationID, CallerRef: fixtureCaller,
		Kind: fixtureCommandKind, IdempotencyKey: fixtureKey, RequestDigest: fixtureDigestB,
		SubmissionID: fixtureSubmissionID, HTTPStatus: 201}
}

func fixtureFinal(scope domain.Scope) FinalFact {
	return FinalFact{Scope: scope, ProofRef: fixtureProofID, SubmissionID: fixtureSubmissionID,
		OperationID: fixtureOperationID, ManifestDigest: fixtureDigestA,
		AuthorizationRef: "auth-evidence", ScanEvidenceRef: "scan-evidence",
		FenceRef: "verification-fence", ReceiptRef: "receipt-ref"}
}

// rawSubmissionArgs 按运行时 SQL 的占位序给出批次事实，供逐列改坏的反向例复用。
func rawSubmissionArgs(scope domain.Scope) []any {
	b := fixtureBatch(scope)
	return []any{b.Scope.TenantID, b.Scope.EnvironmentRef, b.SubmissionID, b.FenceID, b.TaskID,
		b.AttemptID, b.SourceKind, b.Purpose, b.SourceExec, b.Epoch, b.SubmitterRef, b.EmployeeRef,
		b.HolderRef, b.ConfigRef, b.PolicyRef, b.QuotaScopeRef, b.SubmissionKey, b.ManifestDigest,
		b.RequestDigest, domain.SubmissionReserved, b.Deadline}
}

// rawOperationArgs 用另一原键，避免 ON CONFLICT DO NOTHING 掩盖 CHECK 拒绝。
func rawOperationArgs(scope domain.Scope) []any {
	return []any{scope.TenantID, scope.EnvironmentRef, fixtureSecondOpID, fixtureCaller,
		fixtureCommandKind, fixtureRawKey, fixtureDigestB, fixtureSubmissionID,
		domain.OperationAccepted, 201}
}

// rawPartArgs 用另一段号，避免与正向批次的固定段主键冲突。
func rawPartArgs(scope domain.Scope) []any {
	p := fixturePart(scope)
	return []any{p.Scope.TenantID, p.Scope.EnvironmentRef, p.SubmissionID, p.UploadID,
		p.PartNo + 1, p.StorageKind, p.State, p.ExpectedSizeBytes, p.PlainDigest}
}

func seedScope(t *testing.T, tx pgx.Tx, scope domain.Scope) {
	t.Helper()
	_, err := tx.Exec(context.Background(), sqlInsertQuota, scope.TenantID, scope.EnvironmentRef,
		fixtureQuotaScope, "fixture-policy", int64(fixtureQuotaBytes), int64(fixtureQuotaItems))
	if err != nil {
		t.Fatalf("登记容量作用域失败: %v", err)
	}
	if _, err = RegisterFence(context.Background(), tx, fixtureFence(scope)); err != nil {
		t.Fatalf("登记围栏失败: %v", err)
	}
}

func createFixtureBatch(t *testing.T, tx pgx.Tx, scope domain.Scope) *Receipt {
	t.Helper()
	r, err := CreateBatch(context.Background(), tx, fixtureBatch(scope), fixtureItem(scope),
		fixturePart(scope), fixtureCommand(scope))
	if err != nil {
		t.Fatalf("创建批次事务失败: %v", err)
	}
	return r
}

func countRows(t *testing.T, ex Executor, table, tenant string) int {
	t.Helper()
	var n int
	err := ex.QueryRow(context.Background(),
		"SELECT count(*) FROM artifact."+table+" WHERE tenant_id = $1", tenant).Scan(&n)
	if err != nil {
		t.Fatalf("查证 %s 行数失败: %v", table, err)
	}
	return n
}

// requirePgError 核对由具名约束拒绝，不接受「悄悄跳过」或别的错误顶替。
func requirePgError(t *testing.T, err error, code, constraint string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("期望 PostgreSQL %s 拒绝，实际 err=%v", code, err)
	}
	if pgErr.Code != code || (constraint != "" && pgErr.ConstraintName != constraint) {
		t.Fatalf("约束拒绝不符：code=%s constraint=%s", pgErr.Code, pgErr.ConstraintName)
	}
}

// requireFaultCode 核对层间异常同时带已登记错误码与可安全展示描述。
func requireFaultCode(t *testing.T, err error, code int) {
	t.Helper()
	var fault *specconst.Fault
	if !errors.As(err, &fault) || fault.Code() != code {
		t.Fatalf("期望错误码 %d，实际 err=%v", code, err)
	}
	if !strings.Contains(err.Error(), strconv.Itoa(code)) || !strings.Contains(err.Error(), fault.Message()) {
		t.Fatalf("异常须同时带错误码与错误描述: %v", err)
	}
}

func TestFixtureScopeCompositeKeys(t *testing.T) {
	conn := connectFixture(t)
	t.Run("正向_单连接原子写入并查证", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		r := createFixtureBatch(t, tx, scope)
		if r.OperationID != fixtureOperationID || r.Status != domain.OperationAccepted {
			t.Fatalf("原回执不符合: %+v", r)
		}
		for _, table := range []string{"submission", "submission_item", "upload_part", "artifact_operation"} {
			if n := countRows(t, tx, table, fixtureTenant); n != 1 {
				t.Fatalf("%s 行数=%d，应为 1", table, n)
			}
		}
	})
	t.Run("反向_跨租户段事实被组合外键拒绝", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		createFixtureBatch(t, tx, scope)
		args := rawPartArgs(domain.Scope{TenantID: fixtureOtherTenant, EnvironmentRef: fixtureEnvironment})
		_, err := tx.Exec(context.Background(), sqlInsertUploadPart, args...)
		requirePgError(t, err, pgForeignKeyViolation, "fk_upload_part_item")
	})
	t.Run("反向_跨批次段事实被组合外键拒绝", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		createFixtureBatch(t, tx, scope)
		args := rawPartArgs(scope)
		args[2] = fixtureOtherBatchID
		_, err := tx.Exec(context.Background(), sqlInsertUploadPart, args...)
		requirePgError(t, err, pgForeignKeyViolation, "fk_upload_part_item")
	})
	t.Run("反向_跨环境原命令回执被组合外键拒绝", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		createFixtureBatch(t, tx, scope)
		args := rawOperationArgs(domain.Scope{TenantID: fixtureTenant, EnvironmentRef: fixtureOtherEnv})
		_, err := tx.Exec(context.Background(), sqlInsertOperation, args...)
		requirePgError(t, err, pgForeignKeyViolation, "fk_artifact_operation_submission")
	})
	t.Run("反向_跨租户票据被组合外键拒绝", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		createFixtureBatch(t, tx, scope)
		seedArtifactVersion(t, tx, scope)
		_, err := tx.Exec(context.Background(), sqlInsertAccessTicket, ticketArgs(
			domain.Scope{TenantID: fixtureOtherTenant, EnvironmentRef: fixtureEnvironment})...)
		requirePgError(t, err, pgForeignKeyViolation, "fk_access_ticket_artifact")
	})
}

// seedArtifactVersion 只在夹具事务内登记确切逻辑成果与版本，供票据作用域组合外键反例使用。
func seedArtifactVersion(t *testing.T, tx pgx.Tx, scope domain.Scope) {
	t.Helper()
	_, err := tx.Exec(context.Background(), sqlInsertArtifact, scope.TenantID,
		scope.EnvironmentRef, fixtureArtifactID, "owner")
	if err != nil {
		t.Fatalf("登记逻辑成果失败: %v", err)
	}
	_, err = tx.Exec(context.Background(), sqlInsertArtifactVersion, scope.TenantID,
		scope.EnvironmentRef, fixtureVersionID, fixtureArtifactID, fixtureSubmissionID,
		domain.ManifestFirstSlot, fixtureDigestA, int64(fixturePartBytes),
		"application/json", "fixture-version", "locator-ref")
	if err != nil {
		t.Fatalf("登记确切版本失败: %v", err)
	}
}

func ticketArgs(scope domain.Scope) []any {
	return []any{scope.TenantID, scope.EnvironmentRef, fixtureTicketID, "employee", "device",
		fixtureArtifactID, fixtureVersionID, fixtureDigestA, domain.TicketActionRead,
		"ticket-key", fixtureDigestB, time.Now().Add(time.Hour)}
}

func TestFixtureFenceWithoutEpoch(t *testing.T) {
	conn := connectFixture(t)
	t.Run("正向_同坐标跨纪元仍是一条围栏", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		f := fixtureFence(scope)
		f.Epoch = 2
		f.FenceID = fixtureOtherFenceID
		epoch, err := RegisterFence(context.Background(), tx, f)
		if err != nil || epoch != 1 {
			t.Fatalf("跨纪元查证原围栏失败: epoch=%d err=%v", epoch, err)
		}
		var fenceID string
		var current int64
		err = tx.QueryRow(context.Background(), sqlSelectFenceByCoords, scope.TenantID,
			scope.EnvironmentRef, f.TaskID, f.AttemptID, f.SourceKind, f.Purpose,
			f.SourceExec).Scan(&fenceID, &current)
		if err != nil || fenceID != fixtureFenceID || current != 1 {
			t.Fatalf("epoch 被改写或换了围栏: fence=%s epoch=%d err=%v", fenceID, current, err)
		}
		if n := countRows(t, tx, "execution_fence", fixtureTenant); n != 1 {
			t.Fatalf("execution_fence 行数=%d，应为 1", n)
		}
	})
	t.Run("正向_不同租户各自围栏", func(t *testing.T) {
		tx := beginFixture(t, conn)
		seedScope(t, tx, fixtureScope())
		seedScope(t, tx, domain.Scope{TenantID: fixtureOtherTenant, EnvironmentRef: fixtureEnvironment})
		if n := countRows(t, tx, "execution_fence", fixtureOtherTenant); n != 1 {
			t.Fatalf("另一租户围栏行数=%d，应为 1", n)
		}
	})
	t.Run("反向_严格插入同坐标不同纪元被唯一约束拒绝", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		f := fixtureFence(scope)
		_, err := tx.Exec(context.Background(), sqlInsertFence, scope.TenantID, scope.EnvironmentRef,
			f.FenceID, f.TaskID, f.AttemptID, f.SourceKind, f.Purpose, f.SourceExec, f.Epoch, f.State)
		if err != nil {
			t.Fatalf("首条围栏登记失败: %v", err)
		}
		_, err = tx.Exec(context.Background(), sqlInsertFence, scope.TenantID, scope.EnvironmentRef,
			fixtureOtherFenceID, f.TaskID, f.AttemptID, f.SourceKind, f.Purpose,
			f.SourceExec, int64(2), f.State)
		requirePgError(t, err, pgUniqueViolation, "uk_execution_fence_coords")
	})
}

// invariantCase 描述一条「未知填零／伪状态／错摘要」反向例及应由哪条具名约束拒绝。
type invariantCase struct {
	name       string
	statement  string
	args       func(domain.Scope) []any
	seedBatch  bool
	code       string
	constraint string
}

// submissionInvariantCases 覆盖批次作用域、纪元、状态轴、截止与两条摘要的 CHECK／FK 兜底。
func submissionInvariantCases() []invariantCase {
	return []invariantCase{
		{"空请求摘要", sqlInsertSubmission, func(s domain.Scope) []any {
			a := rawSubmissionArgs(s)
			a[18] = ""
			return a
		}, false, pgCheckViolation, "ck_submission_request_digest"},
		{"非规范摘要", sqlInsertSubmission, func(s domain.Scope) []any {
			a := rawSubmissionArgs(s)
			a[17] = "BAD"
			return a
		}, false, pgCheckViolation, "ck_submission_manifest_digest"},
		{"零纪元", sqlInsertSubmission, func(s domain.Scope) []any {
			a := rawSubmissionArgs(s)
			a[9] = int64(0)
			return a
		}, false, pgCheckViolation, "ck_submission_epoch"},
		{"伪状态", sqlInsertSubmission, func(s domain.Scope) []any {
			a := rawSubmissionArgs(s)
			a[19] = "PUBLISHED"
			return a
		}, false, pgCheckViolation, "ck_submission_state"},
		{"空环境", sqlInsertSubmission, func(s domain.Scope) []any {
			a := rawSubmissionArgs(s)
			a[1] = ""
			return a
		}, false, pgCheckViolation, "ck_submission_scope"},
		{"伪截止", sqlInsertSubmission, func(s domain.Scope) []any {
			a := rawSubmissionArgs(s)
			a[20] = time.Now().Add(-time.Hour)
			return a
		}, false, pgCheckViolation, "ck_submission_deadline"},
		{"缺容量作用域", sqlInsertSubmission, func(s domain.Scope) []any {
			a := rawSubmissionArgs(s)
			a[15] = "MISSING"
			return a
		}, false, pgForeignKeyViolation, "fk_submission_quota"},
	}
}

// commandPartInvariantCases 覆盖原命令回执与固定段的条件必填、摘要格式与状态互斥兜底。
func commandPartInvariantCases() []invariantCase {
	return []invariantCase{
		{"未提交却声明成功", sqlInsertOperation, func(s domain.Scope) []any {
			a := rawOperationArgs(s)
			a[8] = domain.OperationSucceeded
			return a
		}, true, pgCheckViolation, "ck_artifact_operation_receipt"},
		{"失败却无失败码", sqlInsertOperation, func(s domain.Scope) []any {
			a := rawOperationArgs(s)
			a[8] = domain.OperationFailed
			return a
		}, true, pgCheckViolation, "ck_artifact_operation_failure"},
		{"空幂等键", sqlInsertOperation, func(s domain.Scope) []any {
			a := rawOperationArgs(s)
			a[5] = ""
			return a
		}, true, pgCheckViolation, "ck_artifact_operation_kind"},
		{"非法同步状态", sqlInsertOperation, func(s domain.Scope) []any {
			a := rawOperationArgs(s)
			a[9] = 99
			return a
		}, true, pgCheckViolation, "ck_artifact_operation_http_status"},
		{"回执空摘要", sqlInsertOperation, func(s domain.Scope) []any {
			a := rawOperationArgs(s)
			a[6] = ""
			return a
		}, true, pgCheckViolation, "ck_artifact_operation_digest"},
		{"零段号", sqlInsertUploadPart, func(s domain.Scope) []any {
			a := rawPartArgs(s)
			a[4] = 0
			return a
		}, true, pgCheckViolation, "ck_upload_part_no"},
		{"未知填零摘要", sqlInsertUploadPart, func(s domain.Scope) []any {
			a := rawPartArgs(s)
			a[8] = ""
			return a
		}, true, pgCheckViolation, "ck_upload_part_plain_digest"},
		{"INTENT 缺意图字段", sqlInsertUploadPart, func(s domain.Scope) []any {
			a := rawPartArgs(s)
			a[6] = domain.PartIntent
			return a
		}, true, pgCheckViolation, "ck_upload_part_intent_fields"},
	}
}

func TestFixtureStateAndDigestInvariants(t *testing.T) {
	conn := connectFixture(t)
	cases := append(submissionInvariantCases(), commandPartInvariantCases()...)
	for _, tc := range cases {
		t.Run("反向_"+tc.name, func(t *testing.T) {
			tx := beginFixture(t, conn)
			scope := fixtureScope()
			seedScope(t, tx, scope)
			if tc.seedBatch {
				createFixtureBatch(t, tx, scope)
			}
			_, err := tx.Exec(context.Background(), tc.statement, tc.args(scope)...)
			requirePgError(t, err, tc.code, tc.constraint)
		})
	}
}

func TestFixtureUnknownNotZeroFilled(t *testing.T) {
	conn := connectFixture(t)
	t.Run("反向_全零摘要失败关闭", func(t *testing.T) {
		if validDigest(fixtureZeroDigest) {
			t.Fatal("全零填充不得当作有效摘要")
		}
		scope := fixtureScope()
		c := fixtureCommand(scope)
		c.RequestDigest = fixtureZeroDigest
		requireFaultCode(t, validateCommand(c), specconst.Invalid)
		b, item, part := fixtureBatch(scope), fixtureItem(scope), fixturePart(scope)
		b.ManifestDigest = fixtureZeroDigest
		requireFaultCode(t, validateBatch(b, item, part), specconst.Invalid)
	})
	t.Run("正向_UNKNOWN 与 PENDING 分开", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		createFixtureBatch(t, tx, scope)
		args := rawPartArgs(scope)
		args[6] = domain.PartUnknown
		if _, err := tx.Exec(context.Background(), sqlInsertUploadPart, args...); err != nil {
			t.Fatalf("登记 UNKNOWN 段事实失败: %v", err)
		}
		var pending, unknown int
		if err := tx.QueryRow(context.Background(), `SELECT
 count(*) FILTER (WHERE state = 'PENDING'), count(*) FILTER (WHERE state = 'UNKNOWN')
 FROM artifact.upload_part WHERE tenant_id = $1`, fixtureTenant).Scan(&pending, &unknown); err != nil {
			t.Fatalf("查证段态失败: %v", err)
		}
		if pending != 1 || unknown != 1 || domain.PartUnknown == domain.PartPending {
			t.Fatalf("UNKNOWN 不得与明确未提交混同: pending=%d unknown=%d", pending, unknown)
		}
	})
}

func TestFixtureOriginalCommandReceipt(t *testing.T) {
	conn := connectFixture(t)
	t.Run("正向_同键同参返原回执", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		createFixtureBatch(t, tx, scope)
		c := fixtureCommand(scope)
		c.OperationID = fixtureSecondOpID
		r, err := RegisterCommand(context.Background(), tx, c)
		if err != nil || r.OperationID != fixtureOperationID || r.RequestDigest != fixtureDigestB {
			t.Fatalf("未返回原回执: %+v err=%v", r, err)
		}
		if n := countRows(t, tx, "artifact_operation", fixtureTenant); n != 1 {
			t.Fatalf("原命令回执行数=%d，应为 1", n)
		}
	})
	t.Run("反向_同键异参 409002", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		createFixtureBatch(t, tx, scope)
		c := fixtureCommand(scope)
		c.OperationID, c.RequestDigest = fixtureSecondOpID, fixtureDigestA
		_, err := RegisterCommand(context.Background(), tx, c)
		requireFaultCode(t, err, specconst.KeyMismatch)
	})
	t.Run("反向_换调用方 409002 且不新建提交", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		createFixtureBatch(t, tx, scope)
		c := fixtureCommand(scope)
		c.OperationID, c.CallerRef = fixtureSecondOpID, fixtureOtherCaller
		_, err := RegisterCommand(context.Background(), tx, c)
		requireFaultCode(t, err, specconst.KeyMismatch)
		if n := countRows(t, tx, "artifact_operation", fixtureTenant); n != 1 {
			t.Fatalf("换身份不得新建提交: 行数=%d", n)
		}
	})
	t.Run("反向_查不到权威结果 503001", func(t *testing.T) {
		tx := beginFixture(t, conn)
		c := fixtureCommand(fixtureScope())
		c.IdempotencyKey = submissionKeyPrefix + "absent"
		_, err := readReceipt(context.Background(), tx, c)
		requireFaultCode(t, err, specconst.DatabaseDown)
	})
	t.Run("正向_最终提交与原回执同事务", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		createFixtureBatch(t, tx, scope)
		if err := FinalizeCommand(context.Background(), tx, fixtureFinal(scope)); err != nil {
			t.Fatalf("最终提交事务失败: %v", err)
		}
		r, err := RegisterCommand(context.Background(), tx, fixtureCommand(scope))
		if err != nil || r.Status != domain.OperationSucceeded || r.ReceiptRef != "receipt-ref" {
			t.Fatalf("终态回执不符: %+v err=%v", r, err)
		}
		var state string
		if err = tx.QueryRow(context.Background(), `SELECT state FROM artifact.submission
 WHERE tenant_id = $1 AND environment_ref = $2`, fixtureTenant, fixtureEnvironment).Scan(&state); err != nil {
			t.Fatalf("查证批次状态失败: %v", err)
		}
		if state != domain.SubmissionCommitted || countRows(t, tx, "commitment", fixtureTenant) != 1 {
			t.Fatalf("提交证明与批次状态未原子写入: state=%s", state)
		}
	})
}

func TestFixtureSingleConnectionAtomicity(t *testing.T) {
	conn := connectFixture(t)
	t.Run("正向_事务内约束失败不残留局部事实", func(t *testing.T) {
		tx := beginFixture(t, conn)
		scope := fixtureScope()
		seedScope(t, tx, scope)
		createFixtureBatch(t, tx, scope)
		if _, err := tx.Exec(context.Background(), "SAVEPOINT fixture_failure"); err != nil {
			t.Fatalf("保存点登记失败: %v", err)
		}
		args := rawPartArgs(scope)
		args[6] = domain.PartIntent
		_, err := tx.Exec(context.Background(), sqlInsertUploadPart, args...)
		requirePgError(t, err, pgCheckViolation, "ck_upload_part_intent_fields")
		if _, err = tx.Exec(context.Background(), "ROLLBACK TO SAVEPOINT fixture_failure"); err != nil {
			t.Fatalf("保存点回滚失败: %v", err)
		}
		if n := countRows(t, tx, "upload_part", fixtureTenant); n != 1 {
			t.Fatalf("约束失败前的已登记事实应仍在事务内: 行数=%d", n)
		}
		if err = tx.Rollback(context.Background()); err != nil {
			t.Fatalf("单连接事务回滚失败: %v", err)
		}
		after := beginFixture(t, conn)
		if n := countRows(t, after, "submission", fixtureTenant); n != 0 {
			t.Fatalf("回滚后隔离库不得残留批次: 行数=%d", n)
		}
	})
}
