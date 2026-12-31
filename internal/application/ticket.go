// AVI-05／AVI-08 的用例边界：票据原键绑定、唯一动作、绝对截止与控制面消费归属。
// 每次重放都重新在线验权；A4 私有动作证据错绑不转交 URL，公开 Ticket 只保留三字段。
package application

import (
	"context"
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

var (
	errTicketShape    = errors.New("票据原键、动作或绝对截止不成立")
	errTicketEvidence = errors.New("A4 私有动作证据不能证明同一原动作与确切 Ref")
)

// TicketReceipt 是公开 Ticket 的三字段，不新增字段、不夹带对象存储直链或正文。
type TicketReceipt struct {
	URL       string
	ExpiresAt string
	Artifact  string
}

// TicketRequest 是原票据签发键与确切 Ref／主体／设备／项目范围的绑定。
type TicketRequest struct {
	Scope          domain.Scope
	IdempotencyKey string
	VersionID      string
	Digest         string
	Action         string
	SubjectRef     string
	DeviceRef      string
	ProjectRef     string
}

// TicketEvidence 是 A4 私有回执可证的原动作与绝对截止，不授正文读取。
type TicketEvidence struct {
	State     string
	ProofRef  string
	URL       string
	ExpiresAt string
	VersionID string
	Digest    string
	Action    string
}

// TicketLookup 是原键重放查证；确定过期不回旧 URL。
type TicketLookup struct {
	Receipt TicketReceipt
	Exists  bool
	Expired bool
}

// TicketPort 分离逐次验权、A4 证据、原键查证与签发，不代理或落库正文。
type TicketPort interface {
	Authorize(ctx context.Context, req TicketRequest) error
	Evidence(ctx context.Context, req TicketRequest) (TicketEvidence, error)
	Original(ctx context.Context, req TicketRequest) (TicketLookup, error)
	Issue(ctx context.Context, req TicketRequest) (TicketReceipt, error)
}

// TicketUseCases 不以当前 head、旧缓存或控制面示例放宽读权判定。
type TicketUseCases struct{ port TicketPort }

func NewTicketUseCases(port TicketPort) (*TicketUseCases, error) {
	if port == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errTicketShape)
	}
	return &TicketUseCases{port: port}, nil
}

// Issue 每次重放先在线验权，再核 A4 证据，最后按原绝对截止签发。
func (u *TicketUseCases) Issue(ctx context.Context,
	req TicketRequest) (TicketReceipt, error) {
	if err := validTicketRequest(req); err != nil {
		return TicketReceipt{}, err
	}
	if err := u.port.Authorize(ctx, req); err != nil {
		return TicketReceipt{}, catalogFault(err)
	}
	evidence, err := u.port.Evidence(ctx, req)
	if err != nil {
		return TicketReceipt{}, catalogFault(err)
	}
	if err = validTicketEvidence(evidence, req); err != nil {
		return TicketReceipt{}, err
	}
	lookup, err := u.port.Original(ctx, req)
	if err != nil {
		return TicketReceipt{}, catalogFault(err)
	}
	if lookup.Exists {
		if lookup.Expired || lookup.Receipt.ExpiresAt != evidence.ExpiresAt {
			return TicketReceipt{}, specconst.Wrap(specconst.ConflictState, errTicketShape)
		}
		return lookup.Receipt, nil
	}
	receipt, err := u.port.Issue(ctx, req)
	if err != nil {
		return TicketReceipt{}, catalogFault(err)
	}
	if receipt.URL != evidence.URL || receipt.ExpiresAt != evidence.ExpiresAt ||
		receipt.Artifact == "" {
		return TicketReceipt{}, specconst.Wrap(specconst.DependencyDown, errTicketEvidence)
	}
	return receipt, nil
}

// validTicketRequest 复核唯一动作、确切 Ref 与主体／设备／项目绑定。
func validTicketRequest(req TicketRequest) error {
	if !req.Scope.Valid() || req.IdempotencyKey == "" || req.VersionID == "" ||
		!domain.ValidDigest(req.Digest) || req.SubjectRef == "" || req.DeviceRef == "" ||
		req.ProjectRef == "" || (req.Action != domain.TicketActionRead &&
		req.Action != domain.TicketActionDownload) {
		return specconst.Wrap(specconst.Invalid, errTicketShape)
	}
	return nil
}

// validTicketEvidence 复核同一原动作、原绝对截止、确切 Ref 与已获准持久状态。
func validTicketEvidence(evidence TicketEvidence, req TicketRequest) error {
	if evidence.State != "ACCEPTED" || evidence.ProofRef == "" || evidence.URL == "" ||
		evidence.ExpiresAt == "" || evidence.VersionID != req.VersionID ||
		evidence.Digest != req.Digest || evidence.Action != req.Action {
		return specconst.Wrap(specconst.DependencyDown, errTicketEvidence)
	}
	return nil
}
