// 运行时 SQL 与 17 表评审稿逐列对齐：作用域只取可信上下文，状态／摘要由命名约束兜底。
// 本文件不改写 DDL、不新增列、不引入第二角色连接或跨库 JOIN。
package postgres

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 运行时可证的字面值；未冻结的期限、容量与阈值一律由调用契约注入，不设线上默认。
const (
	minEpoch            int64 = 1
	minHTTPStatus             = 100
	maxHTTPStatus             = 599
	pgUniqueViolation         = "23505"
	submissionKeyPrefix       = "artifact-submit-v1-"
	purposeRelease            = "RELEASE"
	purposeDebug              = "DEBUG"
	sourceWorkflow            = "WORKFLOW"
	sourceBackground          = "BACKGROUND"
	sourceLocal               = "LOCAL"
)

// 摘要统一 sha256: 加 64 位小写十六进制；不做大小写归一、截断或零值补位。
var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

var (
	errIncompleteScope = errors.New("可信作用域不完整")
	errInvalidFact     = errors.New("状态或摘要不变量不成立")
	errCallerChanged   = errors.New("原幂等键换服务调用方重放")
	errDigestMismatch  = errors.New("同一幂等键对应不同规范化请求摘要")
	errUnknownCommand  = errors.New("原命令回执查证不到权威结果")
)

var (
	submissionStates = map[string]bool{
		domain.SubmissionReserved: true, domain.SubmissionReceiving: true,
		domain.SubmissionVerifying: true, domain.SubmissionCommitted: true,
		domain.SubmissionQuarantined: true, domain.SubmissionRecoveryRequired: true,
	}
	partStates = map[string]bool{
		domain.PartPending: true, domain.PartIntent: true,
		domain.PartVerified: true, domain.PartUnknown: true,
	}
	fenceStates = map[string]bool{"OPEN": true, "ACCEPTED": true, "CLOSED": true, "RECOVERY": true}
	sourceKinds = map[string]bool{
		sourceWorkflow: true, sourceBackground: true, sourceLocal: true,
	}
	purposes = map[string]bool{purposeRelease: true, purposeDebug: true}
	// 完整性查证结论四态，与 integrity_check 评审稿命名约束一致。
	integrityOutcomes = map[string]bool{
		"VERIFIED": true, "MISMATCH": true, "EXPIRED": true, "UNKNOWN": true,
	}
)

// 作用域组合键的事实登记语句：每条 SQL 都以 tenant_id／environment_ref 起首，不接受报文自报身份。
const (
	sqlInsertQuota = `INSERT INTO artifact.storage_quota
 (tenant_id, environment_ref, quota_scope_ref, policy_ref, limit_bytes, limit_items)
 VALUES ($1, $2, $3, $4, $5, $6)`

	sqlInsertFence = `INSERT INTO artifact.execution_fence
 (tenant_id, environment_ref, fence_id, task_id, attempt_id, source_kind, purpose,
  source_execution_id, current_epoch, fence_state)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`

	// 按不含 epoch 的原坐标查证围栏；跨纪元接管共用此锚点，不改写原证明中的 epoch。
	sqlSelectFenceByCoords = `SELECT fence_id, current_epoch FROM artifact.execution_fence
 WHERE tenant_id = $1 AND environment_ref = $2 AND task_id = $3 AND attempt_id = $4
 AND source_kind = $5 AND purpose = $6 AND source_execution_id = $7`

	sqlInsertSubmission = `INSERT INTO artifact.submission
 (tenant_id, environment_ref, submission_id, fence_id, task_id, attempt_id,
  source_kind, purpose, source_execution_id, execution_epoch, submitter_ref, employee_ref,
  holder_ref, config_ref, storage_policy_ref, quota_scope_ref, submission_key,
  manifest_digest, request_digest, state, deadline_at)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15,
  $16, $17, $18, $19, $20, $21)`

	sqlInsertSubmissionItem = `INSERT INTO artifact.submission_item
 (tenant_id, environment_ref, submission_id, slot, upload_id, display_name, media_type,
  role, size_bytes, content_digest, storage_kind, part_size_bytes, part_count,
  source_set_digest)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`

	sqlInsertUploadPart = `INSERT INTO artifact.upload_part
 (tenant_id, environment_ref, submission_id, upload_id, part_no, storage_kind, state,
  expected_size_bytes, plain_digest)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

	// OBJECT 分支在冻结时即登记非用户路径的私有对象键，INLINE 该列必为空。
	sqlInsertObjectPart = `INSERT INTO artifact.upload_part
 (tenant_id, environment_ref, submission_id, upload_id, part_no, storage_kind, state,
  expected_size_bytes, plain_digest, object_key)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`

	sqlInsertArtifact = `INSERT INTO artifact.artifact
 (tenant_id, environment_ref, artifact_id, owner_ref)
 VALUES ($1, $2, $3, $4)`

	sqlInsertArtifactVersion = `INSERT INTO artifact.artifact_version
 (tenant_id, environment_ref, version_id, artifact_id, submission_id, slot,
  content_digest, size_bytes, media_type, name, storage_locator_ref)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`

	sqlInsertAccessTicket = `INSERT INTO artifact.access_ticket
 (tenant_id, environment_ref, ticket_id, employee_ref, device_ref, artifact_id,
  version_id, digest, action, ticket_key_ref, request_digest, expires_at)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`
)

// 原命令回执与最终提交语句：同键同参只查证原回执，终态与证明在同一连接事务原子写入。
const (
	sqlInsertOperation = `INSERT INTO artifact.artifact_operation
 (tenant_id, environment_ref, operation_id, caller_ref, kind, idempotency_key,
  request_digest, submission_id, status, http_status)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
 ON CONFLICT (tenant_id, environment_ref, caller_ref, kind, idempotency_key) DO NOTHING
 RETURNING operation_id`

	sqlSelectOperation = `SELECT operation_id, request_digest, status, http_status,
 COALESCE(receipt_ref, ''), COALESCE(failure_code, '')
 FROM artifact.artifact_operation
 WHERE tenant_id = $1 AND environment_ref = $2 AND caller_ref = $3
 AND kind = $4 AND idempotency_key = $5`

	// 换服务调用方复用原键时按同域同种类查证，拒绝跨身份重放而不新建业务提交。
	sqlSelectCommandCaller = `SELECT caller_ref FROM artifact.artifact_operation
 WHERE tenant_id = $1 AND environment_ref = $2 AND kind = $3 AND idempotency_key = $4
 LIMIT 1`

	sqlInsertCommitment = `INSERT INTO artifact.commitment
 (tenant_id, environment_ref, proof_ref, submission_id, operation_id, manifest_digest,
  authorization_evidence_ref, scan_evidence_ref, verification_fence_ref)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

	sqlUpdateOperationReceipt = `UPDATE artifact.artifact_operation
 SET status = $4, receipt_ref = $5, updated_at = now()
 WHERE tenant_id = $1 AND environment_ref = $2 AND operation_id = $3`

	sqlUpdateSubmissionState = `UPDATE artifact.submission
 SET state = $4, updated_at = now()
 WHERE tenant_id = $1 AND environment_ref = $2 AND submission_id = $3`

	// integrity_check 只追加：不提供 UPDATE／DELETE，也不以 ON CONFLICT 覆盖历史查证。
	sqlInsertIntegrityCheck = `INSERT INTO artifact.integrity_check
 (tenant_id, environment_ref, check_id, proof_ref, version_set_digest,
  retention_revision, outcome, evidence_ref, checked_at, expires_at)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
)

// Executor 是单连接事务内的最小 SQL 分面，不暴露连接池、第二角色连接或跨库引用。
type Executor interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// FenceFact 是执行围栏原坐标事实，唯一键不含 epoch。
type FenceFact struct {
	Scope      domain.Scope
	FenceID    string
	TaskID     string
	AttemptID  string
	SourceKind string
	Purpose    string
	SourceExec string
	Epoch      int64
	State      string
}

// BatchFact 是创建批次事务冻结的原坐标与摘要事实，截止由业务契约给出。
type BatchFact struct {
	Scope          domain.Scope
	SubmissionID   string
	FenceID        string
	TaskID         string
	AttemptID      string
	SourceKind     string
	Purpose        string
	SourceExec     string
	Epoch          int64
	SubmitterRef   string
	EmployeeRef    string
	HolderRef      string
	ConfigRef      string
	PolicyRef      string
	QuotaScopeRef  string
	SubmissionKey  string
	ManifestDigest string
	RequestDigest  string
	Deadline       time.Time
}

// ItemFact 是冻结清单项；父版本三列留空，不用空串或零值表示未知。
type ItemFact struct {
	Scope         domain.Scope
	SubmissionID  string
	Slot          int
	UploadID      string
	DisplayName   string
	MediaType     string
	Role          string
	SizeBytes     int64
	ContentDigest string
	StorageKind   string
	PartSizeBytes int64
	PartCount     int
	SourceDigest  string
}

// PartFact 是固定段的预期事实；PENDING 不伪造意图或验证字段。
type PartFact struct {
	Scope             domain.Scope
	SubmissionID      string
	UploadID          string
	PartNo            int
	StorageKind       string
	State             string
	PrivateKey        string
	ExpectedSizeBytes int64
	PlainDigest       string
}

// CommandFact 是原阶段命令的幂等键域与规范化请求摘要，不含凭据／时钟／追踪头。
type CommandFact struct {
	Scope          domain.Scope
	OperationID    string
	CallerRef      string
	Kind           string
	IdempotencyKey string
	RequestDigest  string
	SubmissionID   string
	HTTPStatus     int
}

// Receipt 是读回的原命令回执事实，不装内容、票据 URL 或秘密。
type Receipt struct {
	OperationID   string
	RequestDigest string
	Status        string
	HTTPStatus    int
	ReceiptRef    string
	FailureCode   string
}

// IntegrityFact 是本次在线查证只追加的事实，列与 integrity_check 评审稿逐列对齐。
type IntegrityFact struct {
	Scope             domain.Scope
	CheckID           string
	ProofRef          string
	VersionSetDigest  string
	RetentionRevision int64
	Outcome           string
	EvidenceRef       string
	CheckedAt         time.Time
	ExpiresAt         time.Time
}

// FinalFact 是最终提交证明与原回执终态的同一事务事实。
type FinalFact struct {
	Scope            domain.Scope
	ProofRef         string
	SubmissionID     string
	OperationID      string
	ManifestDigest   string
	AuthorizationRef string
	ScanEvidenceRef  string
	FenceRef         string
	ReceiptRef       string
}

// RegisterFence 按原坐标登记或只读查证围栏；同坐标跨纪元不新建围栏、不改 current_epoch。
func RegisterFence(ctx context.Context, ex Executor, f FenceFact) (int64, error) {
	if err := validateFence(f); err != nil {
		return 0, err
	}
	args := []any{f.Scope.TenantID, f.Scope.EnvironmentRef, f.TaskID, f.AttemptID,
		f.SourceKind, f.Purpose, f.SourceExec}
	var fenceID string
	var epoch int64
	err := ex.QueryRow(ctx, sqlSelectFenceByCoords, args...).Scan(&fenceID, &epoch)
	if err == nil {
		return epoch, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, specconst.Wrap(specconst.DatabaseDown, err)
	}
	_, err = ex.Exec(ctx, sqlInsertFence, f.Scope.TenantID, f.Scope.EnvironmentRef,
		f.FenceID, f.TaskID, f.AttemptID, f.SourceKind, f.Purpose, f.SourceExec,
		f.Epoch, f.State)
	if err != nil && !isUniqueViolation(err) {
		return 0, specconst.Wrap(specconst.Internal, err)
	}
	// 并发同坐标由 uk_execution_fence_coords 拒绝后按原键查证，不换键、不推断未写。
	if err = ex.QueryRow(ctx, sqlSelectFenceByCoords, args...).Scan(&fenceID, &epoch); err != nil {
		return 0, specconst.Wrap(specconst.DatabaseDown, err)
	}
	return epoch, nil
}

// RegisterCommand 按原幂等键域登记或查证回执：同参返原回执、异参换身份均以 409002 拒绝。
func RegisterCommand(ctx context.Context, ex Executor, c CommandFact) (*Receipt, error) {
	if err := validateCommand(c); err != nil {
		return nil, err
	}
	var prior string
	err := ex.QueryRow(ctx, sqlSelectCommandCaller, c.Scope.TenantID,
		c.Scope.EnvironmentRef, c.Kind, c.IdempotencyKey).Scan(&prior)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, specconst.Wrap(specconst.DatabaseDown, err)
	}
	if err == nil && prior != c.CallerRef {
		return nil, specconst.Wrap(specconst.KeyMismatch, errCallerChanged)
	}
	var operationID string
	err = ex.QueryRow(ctx, sqlInsertOperation, c.Scope.TenantID, c.Scope.EnvironmentRef,
		c.OperationID, c.CallerRef, c.Kind, c.IdempotencyKey, c.RequestDigest,
		c.SubmissionID, domain.OperationAccepted, c.HTTPStatus).Scan(&operationID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, specconst.Wrap(specconst.Internal, err)
	}
	return readReceipt(ctx, ex, c)
}

// readReceipt 只按原键查证权威回执；查不到返回 503001 而非「未受理」。
func readReceipt(ctx context.Context, ex Executor, c CommandFact) (*Receipt, error) {
	var r Receipt
	err := ex.QueryRow(ctx, sqlSelectOperation, c.Scope.TenantID, c.Scope.EnvironmentRef,
		c.CallerRef, c.Kind, c.IdempotencyKey).Scan(&r.OperationID, &r.RequestDigest,
		&r.Status, &r.HTTPStatus, &r.ReceiptRef, &r.FailureCode)
	if err != nil {
		return nil, specconst.Wrap(specconst.DatabaseDown, errUnknownCommand)
	}
	if r.RequestDigest != c.RequestDigest {
		return nil, specconst.Wrap(specconst.KeyMismatch, errDigestMismatch)
	}
	return &r, nil
}

// CreateBatch 在调用方给出的单连接事务内原子写入批次、清单项、固定段与原命令回执。
func CreateBatch(ctx context.Context, tx pgx.Tx, b BatchFact, item ItemFact, part PartFact,
	c CommandFact) (*Receipt, error) {
	if err := validateBatch(b, item, part); err != nil {
		return nil, err
	}
	_, err := tx.Exec(ctx, sqlInsertSubmission, b.Scope.TenantID, b.Scope.EnvironmentRef,
		b.SubmissionID, b.FenceID, b.TaskID, b.AttemptID, b.SourceKind, b.Purpose,
		b.SourceExec, b.Epoch, b.SubmitterRef, b.EmployeeRef, b.HolderRef, b.ConfigRef,
		b.PolicyRef, b.QuotaScopeRef, b.SubmissionKey, b.ManifestDigest, b.RequestDigest,
		domain.SubmissionReserved, b.Deadline)
	if err != nil {
		return nil, specconst.Wrap(specconst.Internal, err)
	}
	_, err = tx.Exec(ctx, sqlInsertSubmissionItem, item.Scope.TenantID, item.Scope.EnvironmentRef,
		item.SubmissionID, item.Slot, item.UploadID, item.DisplayName, item.MediaType,
		item.Role, item.SizeBytes, item.ContentDigest, item.StorageKind, item.PartSizeBytes,
		item.PartCount, item.SourceDigest)
	if err != nil {
		return nil, specconst.Wrap(specconst.Internal, err)
	}
	partArgs := []any{part.Scope.TenantID, part.Scope.EnvironmentRef, part.SubmissionID,
		part.UploadID, part.PartNo, part.StorageKind, part.State,
		part.ExpectedSizeBytes, part.PlainDigest}
	statement := sqlInsertUploadPart
	if part.StorageKind == domain.StorageKindObject {
		statement = sqlInsertObjectPart
		partArgs = append(partArgs, part.PrivateKey)
	}
	_, err = tx.Exec(ctx, statement, partArgs...)
	if err != nil {
		return nil, specconst.Wrap(specconst.Internal, err)
	}
	return RegisterCommand(ctx, tx, c)
}

// FinalizeCommand 把提交证明、原回执终态与批次状态放在同一连接事务内原子写入。
func FinalizeCommand(ctx context.Context, tx pgx.Tx, f FinalFact) error {
	if err := validateFinal(f); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, sqlInsertCommitment, f.Scope.TenantID, f.Scope.EnvironmentRef,
		f.ProofRef, f.SubmissionID, f.OperationID, f.ManifestDigest, f.AuthorizationRef,
		f.ScanEvidenceRef, f.FenceRef)
	if err != nil {
		return specconst.Wrap(specconst.Internal, err)
	}
	_, err = tx.Exec(ctx, sqlUpdateOperationReceipt, f.Scope.TenantID,
		f.Scope.EnvironmentRef, f.OperationID, domain.OperationSucceeded, f.ReceiptRef)
	if err != nil {
		return specconst.Wrap(specconst.Internal, err)
	}
	_, err = tx.Exec(ctx, sqlUpdateSubmissionState, f.Scope.TenantID,
		f.Scope.EnvironmentRef, f.SubmissionID, domain.SubmissionCommitted)
	if err != nil {
		return specconst.Wrap(specconst.Internal, err)
	}
	return nil
}

// AppendIntegrityCheck 只追加一次查证事实；有效期严格大于查证时点，未知不与明确失败合并。
func AppendIntegrityCheck(ctx context.Context, ex Executor, f IntegrityFact) error {
	if err := validateIntegrity(f); err != nil {
		return err
	}
	_, err := ex.Exec(ctx, sqlInsertIntegrityCheck, f.Scope.TenantID, f.Scope.EnvironmentRef,
		f.CheckID, f.ProofRef, f.VersionSetDigest, f.RetentionRevision, f.Outcome,
		f.EvidenceRef, f.CheckedAt, f.ExpiresAt)
	if err != nil {
		return specconst.Wrap(specconst.Internal, err)
	}
	return nil
}

// validateIntegrity 复核作用域、摘要、结论与时点，不改写原证明或历史修订。
func validateIntegrity(f IntegrityFact) error {
	if !f.Scope.Valid() || f.CheckID == "" || f.ProofRef == "" || f.EvidenceRef == "" ||
		!digestPattern.MatchString(f.VersionSetDigest) || f.RetentionRevision < 0 ||
		!integrityOutcomes[f.Outcome] || f.CheckedAt.IsZero() ||
		!f.ExpiresAt.After(f.CheckedAt) {
		return specconst.Wrap(specconst.Invalid, errInvalidFact)
	}
	return nil
}

// validateFence 复核可信作用域、纪元、分支、用途与围栏状态，DB 命名约束仍为最终兜底。
func validateFence(f FenceFact) error {
	if !f.Scope.Valid() || f.FenceID == "" || f.TaskID == "" || f.AttemptID == "" || f.SourceExec == "" {
		return specconst.Wrap(specconst.Invalid, errIncompleteScope)
	}
	if f.Epoch < minEpoch || !fenceStates[f.State] || !sourceKinds[f.SourceKind] || !purposes[f.Purpose] {
		return specconst.Wrap(specconst.Invalid, errInvalidFact)
	}
	return nil
}

// validateBatch 复核两条摘要、状态轴、纪元与截止；不以零值或伪造日期代替未知。
func validateBatch(b BatchFact, item ItemFact, part PartFact) error {
	if !b.Scope.Valid() || !item.Scope.Valid() || !part.Scope.Valid() || b.Deadline.IsZero() {
		return specconst.Wrap(specconst.Invalid, errIncompleteScope)
	}
	if !validDigest(b.ManifestDigest) || !validDigest(b.RequestDigest) ||
		!validDigest(item.ContentDigest) || !validDigest(item.SourceDigest) ||
		!validDigest(part.PlainDigest) {
		return specconst.Wrap(specconst.Invalid, errInvalidFact)
	}
	if b.Epoch < minEpoch || !submissionStates[domain.SubmissionReserved] ||
		!partStates[part.State] || !sourceKinds[b.SourceKind] || !purposes[b.Purpose] ||
		item.Slot < domain.ManifestFirstSlot || part.PartNo < domain.ManifestFirstSlot {
		return specconst.Wrap(specconst.Invalid, errInvalidFact)
	}
	if b.SubmissionKey == "" || b.SubmissionID == "" || b.FenceID == "" ||
		item.SubmissionID != b.SubmissionID || part.SubmissionID != b.SubmissionID ||
		(part.StorageKind == domain.StorageKindObject && part.PrivateKey == "") {
		return specconst.Wrap(specconst.Invalid, errIncompleteScope)
	}
	return nil
}

// validateCommand 复核幂等键域与摘要；动态 token／时钟／追踪头不进入 request_digest。
func validateCommand(c CommandFact) error {
	if !c.Scope.Valid() || c.OperationID == "" || c.CallerRef == "" || c.Kind == "" ||
		c.IdempotencyKey == "" || c.SubmissionID == "" {
		return specconst.Wrap(specconst.Invalid, errIncompleteScope)
	}
	if !validDigest(c.RequestDigest) || c.HTTPStatus < minHTTPStatus || c.HTTPStatus > maxHTTPStatus {
		return specconst.Wrap(specconst.Invalid, errInvalidFact)
	}
	return nil
}

// validateFinal 复核证明、证据引用与摘要；证据正文不入库。
func validateFinal(f FinalFact) error {
	if !f.Scope.Valid() || f.ProofRef == "" || f.SubmissionID == "" || f.OperationID == "" ||
		f.AuthorizationRef == "" || f.ScanEvidenceRef == "" || f.FenceRef == "" || f.ReceiptRef == "" {
		return specconst.Wrap(specconst.Invalid, errIncompleteScope)
	}
	if !validDigest(f.ManifestDigest) {
		return specconst.Wrap(specconst.Invalid, errInvalidFact)
	}
	return nil
}

// validDigest 只接受 sha256: 加 64 位小写十六进制，空串／全零填充都不是有效摘要。
func validDigest(s string) bool {
	if !digestPattern.MatchString(s) {
		return false
	}
	return s[len(domain.DigestPrefix):] != strings.Repeat("0", domain.DigestHexLength)
}

// isUniqueViolation 只用于并发同坐标的登记冲突识别，不把其他 SQL 错误当作可忽略。
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation
}
