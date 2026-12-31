// ACT-01／ACT-02／ACT-03 的用例边界：单库短事务、统一锁序、锁外取证与锁内复核。
// 本包只经窄端口取权威事实；锁内不发起外部调用，不推进 head，不以对象暂存报告成功。
package application

import (
	"context"
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

var (
	errLockOrder   = errors.New("事务锁序或原键边界不成立")
	errEvidenceAge = errors.New("锁外取证时效已过，排队或等锁不得续长")
	errFinalFact   = errors.New("最终提交回执未给出可证终态")
)

// UnifiedLockOrder 是方案 §4.4 的统一锁序；四档顺序固定，不跨域 JOIN 或共享写账号。
var UnifiedLockOrder = []string{
	"quota_row", "batch_parent", "logical_artifact_by_id", "frozen_children_by_pk",
}

// ValidLockOrder 复核注入的锁序未被合并、改写或缩短。
func ValidLockOrder(order []string) bool {
	if len(order) != len(UnifiedLockOrder) {
		return false
	}
	for index, item := range UnifiedLockOrder {
		if order[index] != item {
			return false
		}
	}
	return true
}

// BatchReservation 是同库单连接事务的原回执事实，不含桶名、路径或秘密。
type BatchReservation struct {
	SubmissionID string
	OperationID  string
	ReceiptRef   string
	QuotaRef     string
	Created      bool
}

// BatchReservationPort 在单连接事务内按锁序原子登记批次、冻结项、预占与原命令回执。
type BatchReservationPort interface {
	Reserve(ctx context.Context, key, digest string) (BatchReservation, error)
}

// BatchTransactionUseCases 只按原键查证或受理，不换键重建、不在锁内调用权威端。
type BatchTransactionUseCases struct{ port BatchReservationPort }

func NewBatchTransactionUseCases(port BatchReservationPort) (*BatchTransactionUseCases, error) {
	if port == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errLockOrder)
	}
	return &BatchTransactionUseCases{port: port}, nil
}

// Reserve 同键同参并发只返回同一原受理回执；唯一索引兜底由权威端口保证。
func (u *BatchTransactionUseCases) Reserve(ctx context.Context, key,
	digest string) (BatchReservation, error) {
	if !domain.ValidSubmissionKey(key) || !domain.ValidDigest(digest) {
		return BatchReservation{}, specconst.Wrap(specconst.InvalidFormat, errLockOrder)
	}
	reservation, err := u.port.Reserve(ctx, key, digest)
	if err != nil {
		return BatchReservation{}, catalogFault(err)
	}
	if reservation.SubmissionID == "" || reservation.OperationID == "" ||
		reservation.ReceiptRef == "" || reservation.QuotaRef == "" {
		return BatchReservation{}, specconst.Wrap(specconst.DependencyDown, errLockOrder)
	}
	return reservation, nil
}

// VerificationBundle 是锁外取得的资格与证据集合；时效不随排队或等锁延长。
type VerificationBundle struct {
	AllPartsVerified bool
	PartOrder        bool
	WholeFileDigest  string
	ScanPassed       bool
	ObjectVersion    string
	Readable         bool
	ExpiresAt        int64
}

// FinalOutcome 是原操作终态；head 在最终短事务中必须保持为空。
type FinalOutcome struct {
	Status     string
	ProofRef   string
	HeadRef    string
	ReceiptRef string
}

// FinalPort 分离锁外取证、锁内复核提交与应答丢失后的原键只读查证。
type FinalPort interface {
	Collect(ctx context.Context, key string) (VerificationBundle, error)
	Commit(ctx context.Context, key string, evidence VerificationBundle,
		now int64) (FinalOutcome, error)
	Read(ctx context.Context, key string) (FinalOutcome, error)
}

// FinalTransactionUseCases 把一项校验失败、回滚与重取证都收敛为不报告成功。
type FinalTransactionUseCases struct {
	port  FinalPort
	clock Clock
}

func NewFinalTransactionUseCases(port FinalPort, clock Clock) (*FinalTransactionUseCases, error) {
	if port == nil || clock == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errEvidenceAge)
	}
	return &FinalTransactionUseCases{port: port, clock: clock}, nil
}

// Commit 先在锁外取证，再在锁内按时钟复核时效；任一失败整批不提交。
func (u *FinalTransactionUseCases) Commit(ctx context.Context, key string) (FinalOutcome, error) {
	if !domain.ValidSubmissionKey(key) {
		return FinalOutcome{}, specconst.Wrap(specconst.InvalidFormat, errLockOrder)
	}
	evidence, err := u.collectValid(ctx, key)
	if err != nil {
		return FinalOutcome{}, err
	}
	now := u.clock.NowUnixMilli()
	if now > evidence.ExpiresAt {
		// 重新取证一次，不用排队时间放宽或续长原证据期限。
		evidence, err = u.collectValid(ctx, key)
		if err != nil {
			return FinalOutcome{}, err
		}
		if u.clock.NowUnixMilli() > evidence.ExpiresAt {
			return FinalOutcome{}, specconst.Wrap(specconst.Expired, errEvidenceAge)
		}
	}
	outcome, err := u.port.Commit(ctx, key, evidence, u.clock.NowUnixMilli())
	if err != nil {
		return FinalOutcome{}, catalogFault(err)
	}
	return finalizeOutcome(outcome), nil
}

// collectValid 复核六项锁外校验；一项不通过即不进入最终短事务。
func (u *FinalTransactionUseCases) collectValid(ctx context.Context,
	key string) (VerificationBundle, error) {
	evidence, err := u.port.Collect(ctx, key)
	if err != nil {
		return VerificationBundle{}, catalogFault(err)
	}
	if !evidence.AllPartsVerified || !evidence.PartOrder || !evidence.ScanPassed ||
		!evidence.Readable || evidence.ObjectVersion == "" ||
		!domain.ValidDigest(evidence.WholeFileDigest) || evidence.ExpiresAt <= 0 {
		return VerificationBundle{}, specconst.Wrap(specconst.ConflictState, errEvidenceAge)
	}
	return evidence, nil
}

// finalizeOutcome 只回可证终态；非 SUCCEEDED 不附证明，head 被推进即按待恢复失败关闭。
func finalizeOutcome(outcome FinalOutcome) FinalOutcome {
	if outcome.HeadRef != "" {
		return FinalOutcome{Status: domain.OperationRecoveryRequired,
			ReceiptRef: outcome.ReceiptRef}
	}
	if outcome.Status == domain.OperationSucceeded && outcome.ProofRef != "" {
		return outcome
	}
	return FinalOutcome{Status: outcome.Status, ReceiptRef: outcome.ReceiptRef}
}

// Read 只按原键查证，不换键重建、不补摘要、不重跑执行。
func (u *FinalTransactionUseCases) Read(ctx context.Context, key string) (FinalOutcome, error) {
	if !domain.ValidSubmissionKey(key) {
		return FinalOutcome{}, specconst.Wrap(specconst.InvalidFormat, errLockOrder)
	}
	outcome, err := u.port.Read(ctx, key)
	if err != nil {
		return FinalOutcome{}, catalogFault(err)
	}
	if !validOperationStatus(outcome.Status) {
		return FinalOutcome{}, specconst.Wrap(specconst.DependencyDown, errFinalFact)
	}
	return finalizeOutcome(outcome), nil
}
