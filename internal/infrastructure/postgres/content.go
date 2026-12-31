// 内容分支编排：锁外单次条件写 → 原私有键只读查证 → 同一 content 写角色单连接事务原子登记事实。
// 库内只留可核对事实与稳定引用，不承载密文／明文正文、包封字节或供应商原始报文。
package postgres

import (
	"context"
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"

	"github.com/jackc/pgx/v5"
)

var (
	errContentIncomplete  = errors.New("内容分支事实不完整")
	errInlineUnsigned     = errors.New("INLINE 承载位置与 KMS 包封策略未签认")
	errMissingContentPort = errors.New("内容分支窄端口缺分面")
	errNonceReused        = errors.New("段 nonce 已用于其他段")
	errIntentClaimed      = errors.New("段写意图已被并发占用")
	errOutcomeInvalid     = errors.New("认证摘要或确切对象版本不成立")
)

// 内容分支的运行时 SQL；意图与已验证事实分别登记，且都带作用域组合键。
const (
	sqlInsertKeyEnvelope = `INSERT INTO artifact.key_envelope
 (tenant_id, environment_ref, envelope_id, key_version_ref, wrapped_key_ref, algorithm)
 VALUES ($1, $2, $3, $4, $5, $6)`

	sqlCountPartNonce = `SELECT count(*) FROM artifact.upload_part
 WHERE tenant_id = $1 AND environment_ref = $2 AND nonce = $3
 AND NOT (upload_id = $4 AND part_no = $5)`

	// 冻结段分支不可改写；登记事实前与清单冻结值比对，拒绝 INLINE／OBJECT 外推。
	sqlSelectPartStorageKind = `SELECT storage_kind FROM artifact.upload_part
 WHERE tenant_id = $1 AND environment_ref = $2 AND upload_id = $3
 AND part_no = $4 AND submission_id = $5`

	sqlMarkPartIntent = `UPDATE artifact.upload_part SET
 state = 'INTENT', key_ref = $6, envelope_ref = $7, nonce = $8,
 crypto_schema = $9, intent_at = now(), write_fence_ref = $10, updated_at = now()
 WHERE tenant_id = $1 AND environment_ref = $2 AND upload_id = $3
 AND part_no = $4 AND submission_id = $5 AND state = 'PENDING'`

	sqlMarkPartVerified = `UPDATE artifact.upload_part SET
 state = 'VERIFIED', object_version = $6, cipher_digest = $7,
 stored_size_bytes = $8, verified_at = now(), updated_at = now()
 WHERE tenant_id = $1 AND environment_ref = $2 AND upload_id = $3
 AND part_no = $4 AND submission_id = $5 AND state = 'INTENT'`

	sqlMarkPartUnknown = `UPDATE artifact.upload_part
 SET state = 'UNKNOWN', updated_at = now()
 WHERE tenant_id = $1 AND environment_ref = $2 AND upload_id = $3
 AND part_no = $4 AND submission_id = $5 AND state = 'INTENT'`
)

// ContentRegistrar 只持三个窄端口与一个显式隔离候选开关，不持连接池或第二角色连接。
type ContentRegistrar struct {
	writer          application.ConditionalWriter
	reader          application.ContentProofReader
	keys            application.KeyEnvelopePort
	inlineCandidate bool
}

// NewContentRegistrar 显式注入窄端口；INLINE 承载未获 ASDB-Q3／F03／F04 签认前默认失败关闭。
func NewContentRegistrar(writer application.ConditionalWriter, reader application.ContentProofReader,
	keys application.KeyEnvelopePort, inlineCandidate bool) (*ContentRegistrar, error) {
	if writer == nil || reader == nil || keys == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errMissingContentPort)
	}
	return &ContentRegistrar{writer: writer, reader: reader, keys: keys,
		inlineCandidate: inlineCandidate}, nil
}

// PrepareIntent 在单连接事务登记唯一写意图并固化 AAD／密钥引用；并发重放不换键覆盖。
func (r *ContentRegistrar) PrepareIntent(ctx context.Context, tx pgx.Tx,
	f application.ContentFact) (application.PreparedContent, error) {
	var empty application.PreparedContent
	if err := r.checkBranch(f); err != nil {
		return empty, err
	}
	refs, err := r.keys.PrepareKey(ctx, f.Key)
	if err != nil || refs.KeyRef == "" || refs.EnvelopeID == "" || refs.KeyVersionRef == "" ||
		refs.WrappedKeyRef == "" || refs.Algorithm == "" {
		return empty, specconst.Wrap(specconst.DependencyDown, errMissingContentPort)
	}
	aad, err := application.BindAAD(aadFactOf(f, refs.KeyVersionRef))
	if err != nil {
		return empty, err
	}
	if err = checkNonce(ctx, tx, f); err != nil {
		return empty, err
	}
	tag, err := tx.Exec(ctx, sqlMarkPartIntent, f.Key.Scope.TenantID, f.Key.Scope.EnvironmentRef,
		f.Key.UploadID, f.Key.PartNo, f.Key.SubmissionID, refs.KeyRef, refs.EnvelopeID,
		f.Nonce, refs.Algorithm, f.WriteFenceRef)
	if err != nil {
		return empty, specconst.Wrap(specconst.Internal, err)
	}
	if tag.RowsAffected() != 1 {
		return empty, specconst.Wrap(specconst.ConflictState, errIntentClaimed)
	}
	return application.PreparedContent{
		Spec: application.ContentSpec{Key: f.Key, AAD: aad, StorageKind: f.StorageKind,
			Nonce: f.Nonce, KeyVersionRef: refs.KeyVersionRef,
			ExpectedBytes: f.PlainBytes, PlainDigest: f.PlainDigest},
		Refs: refs,
	}, nil
}

// VerifyOutsideLock 在锁外单次条件写；响应不明只按原私有键只读查证，未知保留 UNKNOWN、不换键。
func (r *ContentRegistrar) VerifyOutsideLock(ctx context.Context,
	p application.PreparedContent) (application.WriteOutcome, error) {
	outcome, err := r.writer.ConditionalWrite(ctx, p.Spec)
	if err == nil && outcome.State == domain.PartVerified && validOutcome(outcome, p.Spec.StorageKind) {
		return outcome, nil
	}
	proof, err := r.reader.ReadProof(ctx, p.Spec.Key)
	if err != nil || proof.State != domain.PartVerified || !validOutcome(proof, p.Spec.StorageKind) {
		return application.WriteOutcome{State: domain.PartUnknown}, nil
	}
	return proof, nil
}

// CommitFacts 把包封引用、已验证段事实与定位在同一连接事务内原子登记，不保存字节正文。
func (r *ContentRegistrar) CommitFacts(ctx context.Context, tx pgx.Tx, f application.ContentFact,
	p application.PreparedContent, outcome application.WriteOutcome) error {
	if err := r.checkBranch(f); err != nil {
		return err
	}
	if outcome.State != domain.PartVerified || !validOutcome(outcome, f.StorageKind) {
		return specconst.Wrap(specconst.Invalid, errOutcomeInvalid)
	}
	if err := checkNonce(ctx, tx, f); err != nil {
		return err
	}
	var frozen string
	err := tx.QueryRow(ctx, sqlSelectPartStorageKind, f.Key.Scope.TenantID,
		f.Key.Scope.EnvironmentRef, f.Key.UploadID, f.Key.PartNo,
		f.Key.SubmissionID).Scan(&frozen)
	if err != nil || frozen != f.StorageKind {
		return specconst.Wrap(specconst.Invalid, errContentIncomplete)
	}
	_, err = tx.Exec(ctx, sqlInsertKeyEnvelope, f.Key.Scope.TenantID, f.Key.Scope.EnvironmentRef,
		p.Refs.EnvelopeID, p.Refs.KeyVersionRef, p.Refs.WrappedKeyRef, p.Refs.Algorithm)
	if err != nil {
		return specconst.Wrap(specconst.Internal, err)
	}
	var objectVersion any
	if f.StorageKind == domain.StorageKindObject {
		objectVersion = outcome.ObjectVersion
	}
	tag, err := tx.Exec(ctx, sqlMarkPartVerified, f.Key.Scope.TenantID, f.Key.Scope.EnvironmentRef,
		f.Key.UploadID, f.Key.PartNo, f.Key.SubmissionID, objectVersion,
		outcome.CipherDigest, outcome.StoredBytes)
	if err != nil {
		return specconst.Wrap(specconst.Internal, err)
	}
	if tag.RowsAffected() != 1 {
		return specconst.Wrap(specconst.ConflictState, errIntentClaimed)
	}
	_, err = tx.Exec(ctx, sqlInsertArtifactVersion, f.Key.Scope.TenantID,
		f.Key.Scope.EnvironmentRef, f.VersionID, f.ArtifactID, f.Key.SubmissionID,
		f.Key.Slot, f.PlainDigest, f.PlainBytes, f.MediaType, f.DisplayName,
		f.StorageLocatorRef)
	if err != nil {
		return specconst.Wrap(specconst.Internal, err)
	}
	return nil
}

// RegisterContent 串起意图、锁外条件写／查证与最终短事务；未知保留占额并返回 UNKNOWN。
func (r *ContentRegistrar) RegisterContent(ctx context.Context, conn *pgx.Conn,
	f application.ContentFact) (string, error) {
	if err := r.checkBranch(f); err != nil {
		return "", err
	}
	intentTx, err := conn.Begin(ctx)
	if err != nil {
		return "", specconst.Wrap(specconst.DatabaseDown, err)
	}
	p, err := r.PrepareIntent(ctx, intentTx, f)
	if err != nil {
		_ = intentTx.Rollback(ctx)
		return "", err
	}
	if err = intentTx.Commit(ctx); err != nil {
		return "", specconst.Wrap(specconst.DatabaseDown, err)
	}
	outcome, err := r.VerifyOutsideLock(ctx, p)
	if err != nil {
		return "", err
	}
	factTx, err := conn.Begin(ctx)
	if err != nil {
		return "", specconst.Wrap(specconst.DatabaseDown, err)
	}
	defer func() { _ = factTx.Rollback(ctx) }()
	if outcome.State == domain.PartUnknown {
		if err = markUnknown(ctx, factTx, f.Key); err != nil {
			return "", err
		}
		if err = factTx.Commit(ctx); err != nil {
			return "", specconst.Wrap(specconst.DatabaseDown, err)
		}
		return domain.PartUnknown, nil
	}
	if err = r.CommitFacts(ctx, factTx, f, p, outcome); err != nil {
		return "", err
	}
	if err = factTx.Commit(ctx); err != nil {
		return "", specconst.Wrap(specconst.DatabaseDown, err)
	}
	return domain.PartVerified, nil
}

// checkBranch 复核可信作用域、私有键与写围栏；INLINE 只在显式隔离候选开启时可进入。
func (r *ContentRegistrar) checkBranch(f application.ContentFact) error {
	if !f.Key.Scope.Valid() || f.Key.SubmissionID == "" || f.Key.UploadID == "" ||
		f.Key.PrivateKey == "" || f.Nonce == "" || f.WriteFenceRef == "" ||
		f.Key.Slot < domain.ManifestFirstSlot || f.Key.PartNo < domain.ManifestFirstSlot {
		return specconst.Wrap(specconst.Invalid, errContentIncomplete)
	}
	if f.StorageKind == domain.StorageKindInline && !r.inlineCandidate {
		return specconst.Wrap(specconst.DependencyDown, errInlineUnsigned)
	}
	if f.StorageKind != domain.StorageKindInline && f.StorageKind != domain.StorageKindObject {
		return specconst.Wrap(specconst.Invalid, errContentIncomplete)
	}
	return nil
}

// aadFactOf 把可证分量交由应用层统一绑定，仓储层不另算 AAD。
func aadFactOf(f application.ContentFact, keyVersion string) application.AADFact {
	return application.AADFact{Key: f.Key, StorageKind: f.StorageKind, Nonce: f.Nonce,
		KeyVersionRef: keyVersion, ExpectedBytes: f.PlainBytes, PlainDigest: f.PlainDigest}
}

// checkNonce 在同一事务内复核段 nonce 不与其他段复用；DDL 不改、不新增唯一索引。
func checkNonce(ctx context.Context, tx pgx.Tx, f application.ContentFact) error {
	var count int
	err := tx.QueryRow(ctx, sqlCountPartNonce, f.Key.Scope.TenantID,
		f.Key.Scope.EnvironmentRef, f.Nonce, f.Key.UploadID, f.Key.PartNo).Scan(&count)
	if err != nil {
		return specconst.Wrap(specconst.DatabaseDown, err)
	}
	if count != 0 {
		return specconst.Wrap(specconst.ConflictState, errNonceReused)
	}
	return nil
}

// validOutcome 复核认证摘要、实际长度与 OBJECT 的确切版本；INLINE 不得带对象版本。
func validOutcome(o application.WriteOutcome, kind string) bool {
	if !validDigest(o.CipherDigest) || o.StoredBytes < 0 {
		return false
	}
	if kind == domain.StorageKindObject {
		return o.ObjectVersion != ""
	}
	return o.ObjectVersion == ""
}

// markUnknown 只把意图转为 UNKNOWN，保留 nonce／密钥引用与占额，不换键、不覆盖、不推断未写。
func markUnknown(ctx context.Context, tx pgx.Tx, key application.ContentKey) error {
	_, err := tx.Exec(ctx, sqlMarkPartUnknown, key.Scope.TenantID, key.Scope.EnvironmentRef,
		key.UploadID, key.PartNo, key.SubmissionID)
	if err != nil {
		return specconst.Wrap(specconst.Internal, err)
	}
	return nil
}
