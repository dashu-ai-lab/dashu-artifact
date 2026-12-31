// ACT-04 的用例边界：原提交事实／本次完整性证据／当前查证授权三层分离。
// 每次查证都在线核验，不用 ETag、旧缓存、当前 head 或调用者摘要替代，也不回正文。
package application

import (
	"context"
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

var (
	errLayerShape    = errors.New("三层证据坐标或时效不成立")
	errStaleEvidence = errors.New("本次完整性证据不是在线核验结果")
	errProofNotGrant = errors.New("证明不是访问凭证或恢复许可")
)

// 三层证据的具名标识，不合并为单一枚举或缓存键。
const (
	LayerOriginalFact         = "ORIGINAL_FACT"
	LayerIntegrityEvidence    = "INTEGRITY_EVIDENCE"
	LayerCurrentAuthorization = "CURRENT_AUTHORIZATION"
)

// 完整性查证结论：未知与明确失败分开，不推断未写。
const (
	IntegrityVerified = "VERIFIED"
	IntegrityMismatch = "MISMATCH"
	IntegrityExpired  = "EXPIRED"
	IntegrityUnknown  = "UNKNOWN"
)

// OriginalFact 是内容已销毁后仍可查的不可变墓碑与原证明事实。
type OriginalFact struct {
	ProofRef         string
	SubmissionID     string
	OperationID      string
	ManifestDigest   string
	VersionIDs       []string
	ContentDestroyed bool
}

// IntegrityCheckRecord 是只追加的本次完整性查证事实，不含正文或恢复许可。
type IntegrityCheckRecord struct {
	Scope             domain.Scope
	CheckID           string
	ProofRef          string
	VersionSetDigest  string
	RetentionRevision int64
	Outcome           string
	EvidenceRef       string
	CheckedAt         int64
	ExpiresAt         int64
}

// VerificationRequest 是当前在线查证的入参；四个非权威提示只登记，不参与核验放行。
type VerificationRequest struct {
	ProofRef      string
	SubjectRef    string
	Now           int64
	ETag          string
	CurrentHead   string
	CachedCheckID string
	CallerDigest  string
}

// IntegrityView 只回原事实与本次查证锚点，不授正文读取或恢复写入。
type IntegrityView struct {
	Layer        string
	Original     OriginalFact
	CheckID      string
	EvidenceRef  string
	CheckedAt    int64
	ExpiresAt    int64
	VersionIDs   []string
	ContentBytes []byte
}

// IntegrityPort 分离原事实读回、在线核验与只追加登记；每次查证都重新核验。
type IntegrityPort interface {
	Original(ctx context.Context, proofRef string) (OriginalFact, error)
	OnlineVerify(ctx context.Context, req VerificationRequest) (IntegrityCheckRecord, error)
	Append(ctx context.Context, record IntegrityCheckRecord) error
}

// IntegrityEvidenceUseCases 不做缓存、不按时间挑版本、不把证明当访问凭证。
type IntegrityEvidenceUseCases struct{ port IntegrityPort }

func NewIntegrityEvidenceUseCases(port IntegrityPort) (*IntegrityEvidenceUseCases, error) {
	if port == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errLayerShape)
	}
	return &IntegrityEvidenceUseCases{port: port}, nil
}

// ReadOriginal 只回不可变原事实；内容销毁仍按审计权限返回墓碑，不伪造新证据。
func (u *IntegrityEvidenceUseCases) ReadOriginal(ctx context.Context,
	proofRef string) (OriginalFact, error) {
	if proofRef == "" {
		return OriginalFact{}, specconst.Wrap(specconst.Missing, errLayerShape)
	}
	fact, err := u.port.Original(ctx, proofRef)
	if err != nil {
		return OriginalFact{}, catalogFault(err)
	}
	if fact.ProofRef != proofRef || fact.ManifestDigest == "" {
		return OriginalFact{}, specconst.Wrap(specconst.DependencyDown, errLayerShape)
	}
	return fact, nil
}

// Verify 在线核验后只追加一次本次证据，忽略 ETag／head／旧缓存／调用者摘要。
func (u *IntegrityEvidenceUseCases) Verify(ctx context.Context,
	req VerificationRequest) (IntegrityView, error) {
	if req.ProofRef == "" || req.SubjectRef == "" || req.Now <= 0 {
		return IntegrityView{}, specconst.Wrap(specconst.Missing, errLayerShape)
	}
	fact, err := u.ReadOriginal(ctx, req.ProofRef)
	if err != nil {
		return IntegrityView{}, err
	}
	record, err := u.port.OnlineVerify(ctx, req)
	if err != nil {
		return IntegrityView{}, catalogFault(err)
	}
	if err = freshCheck(record, req); err != nil {
		return IntegrityView{}, err
	}
	if err = u.port.Append(ctx, record); err != nil {
		return IntegrityView{}, catalogFault(err)
	}
	return IntegrityView{Layer: LayerIntegrityEvidence, Original: fact,
		CheckID: record.CheckID, EvidenceRef: record.EvidenceRef,
		CheckedAt: record.CheckedAt, ExpiresAt: record.ExpiresAt,
		VersionIDs: fact.VersionIDs}, nil
}

// freshCheck 复核本次在线证据的绑定、结论、时效与「非旧缓存」。
func freshCheck(record IntegrityCheckRecord, req VerificationRequest) error {
	if record.ProofRef != req.ProofRef || record.CheckID == "" ||
		record.CheckID == req.CachedCheckID || record.EvidenceRef == "" ||
		!domain.ValidDigest(record.VersionSetDigest) || record.Outcome != IntegrityVerified ||
		record.CheckedAt < req.Now || record.ExpiresAt <= record.CheckedAt {
		return specconst.Wrap(specconst.ConflictState, errStaleEvidence)
	}
	return nil
}

// RejectProofAsCredential 明确拒绝以证明或限时证据换取正文读取或恢复写入。
func (u *IntegrityEvidenceUseCases) RejectProofAsCredential() error {
	return specconst.Wrap(specconst.Forbidden, errProofNotGrant)
}
