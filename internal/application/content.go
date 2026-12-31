// 内容分支窄端口：只传可信作用域、稳定私有键、引用与可核对事实，不传密文字节或供应商原始报文。
// 本包只依赖领域与已登记码，不访问 SQL、网络协议或适配器；锁外条件写与锁内事务顺序由仓储层编排。
package application

import (
	"context"
	"errors"
	"strconv"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

var errAADIncomplete = errors.New("AAD 绑定分量不完整")

// ContentKey 是受管加密侧／私有对象的稳定私有键，不是可访问 URL、桶名或用户路径。
type ContentKey struct {
	Scope        domain.Scope
	SubmissionID string
	Slot         int
	UploadID     string
	PartNo       int
	PrivateKey   string
}

// AADFact 是 AAD 绑定的全部可证分量，任一缺失或零值即失败关闭。
type AADFact struct {
	Key           ContentKey
	StorageKind   string
	Nonce         string
	KeyVersionRef string
	ExpectedBytes int64
	PlainDigest   string
}

// KeyRefs 是 KMS 包封的稳定引用，不含明文内容密钥、包封字节或旧默认密钥回落。
type KeyRefs struct {
	KeyRef        string
	EnvelopeID    string
	KeyVersionRef string
	WrappedKeyRef string
	Algorithm     string
}

// ContentSpec 是锁外单次条件写入参；AAD 由 BindAAD 绑定后随受管加密侧核对。
type ContentSpec struct {
	Key           ContentKey
	AAD           string
	StorageKind   string
	Nonce         string
	KeyVersionRef string
	ExpectedBytes int64
	PlainDigest   string
}

// WriteOutcome 是条件写或只读查证的可核对结果；UNKNOWN 不推断未写、不换键。
type WriteOutcome struct {
	State         string
	ObjectVersion string
	CipherDigest  string
	StoredBytes   int64
}

// ContentFact 是同一 content 写角色同一连接事务登记的事实与稳定引用集合。
type ContentFact struct {
	Key               ContentKey
	StorageKind       string
	Nonce             string
	PlainBytes        int64
	PlainDigest       string
	WriteFenceRef     string
	ArtifactID        string
	VersionID         string
	DisplayName       string
	MediaType         string
	StorageLocatorRef string
}

// PreparedContent 固化本段的私有键、AAD 与密钥引用，丢应答查证时只按原值复用。
type PreparedContent struct {
	Spec ContentSpec
	Refs KeyRefs
}

// KeyEnvelopePort 只返回稳定引用；密钥不可用或轮换未批准时失败关闭，不降级明文。
type KeyEnvelopePort interface {
	PrepareKey(ctx context.Context, key ContentKey) (KeyRefs, error)
}

// ConditionalWriter 在锁外按原私有键单次条件写；响应不明返回 UNKNOWN，不换键重试或覆盖。
type ConditionalWriter interface {
	ConditionalWrite(ctx context.Context, spec ContentSpec) (WriteOutcome, error)
}

// ContentProofReader 只按原私有键查证确切版本与认证摘要，不以普通 404／ETag 证明未写。
type ContentProofReader interface {
	ReadProof(ctx context.Context, key ContentKey) (WriteOutcome, error)
}

// BindAAD 把作用域、批次、slot、part_no、长度／摘要与密钥版本绑定成 sha256: 规范摘要。
func BindAAD(f AADFact) (string, error) {
	if !f.Key.Scope.Valid() || f.Key.SubmissionID == "" || f.Key.UploadID == "" ||
		f.Key.PrivateKey == "" || f.Nonce == "" || f.KeyVersionRef == "" || f.ExpectedBytes < 0 ||
		f.Key.Slot < domain.ManifestFirstSlot || f.Key.PartNo < domain.ManifestFirstSlot ||
		!domain.ValidDigest(f.PlainDigest) || (f.StorageKind != domain.StorageKindInline &&
		f.StorageKind != domain.StorageKindObject) {
		return "", specconst.Wrap(specconst.Invalid, errAADIncomplete)
	}
	parts := []string{f.Key.Scope.TenantID, f.Key.Scope.EnvironmentRef, f.Key.SubmissionID,
		strconv.Itoa(f.Key.Slot), f.Key.UploadID, strconv.Itoa(f.Key.PartNo), f.Key.PrivateKey,
		f.StorageKind, f.Nonce, f.KeyVersionRef, strconv.FormatInt(f.ExpectedBytes, 10), f.PlainDigest}
	// AAD 与键／摘要共用领域层 LP(x) 编码，不保留第二套长度前缀写法。
	bound, err := domain.Digest(parts...)
	if err != nil {
		return "", specconst.Wrap(specconst.Invalid, err)
	}
	return bound, nil
}
