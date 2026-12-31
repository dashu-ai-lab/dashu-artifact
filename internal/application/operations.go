// 03–07 目录的用例边界：固定段计划与四条段态、封存受理、原操作状态及 FACT／ACCEPTANCE 证据分层。
// 只经窄端口取权威事实，不缓存证据、不跨阶段复用、不以普通 404 或超时推断未写。
package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

const (
	partMediaType       = "application/octet-stream"
	contentDigestPrefix = "sha-256=:"
	// 07 的两种证据用途；ACCEPTANCE 是独立限时完整性证据，不授接纳保护。
	EvidenceUseFact       = "FACT"
	EvidenceUseAcceptance = "ACCEPTANCE"
	evidenceUseFact       = EvidenceUseFact
	evidenceUseAccept     = EvidenceUseAcceptance
)

var (
	errPartShape        = errors.New("段上传的媒体类型、长度或摘要格式不成立")
	errPartDigest       = errors.New("Content-Digest 与原明文字节不一致")
	errPartNoWrite      = errors.New("段态不允许第二次物理写")
	errPartNoEligible   = errors.New("无权威确认的当前段写资格")
	errPartPlan         = errors.New("段号不在固定段计划内")
	errCommitShape      = errors.New("封存原键或全段验证状态不成立")
	errEvidenceShape    = errors.New("原六坐标、evidence_use 或 proof_ref 不成立")
	errEvidenceMismatch = errors.New("proof_ref 与原坐标或原提交不匹配")
	errPhaseReused      = errors.New("阶段证据被跨阶段复用")
)

// partPlanSlots 是固定段计划的容量上限；实际计划只回显，不由此推断段号含义。
const partPlanSlots = 8

// PartQuery 只含原 upload_id + part_no 的只读查证坐标，写资格不来自请求自报。
type PartQuery struct {
	Scope    domain.Scope
	UploadID string
	PartNo   int
}

// PartObservation 是权威只读观测：段态与三项当前写资格事实由端口给出。
type PartObservation struct {
	UploadID                string
	PartNo                  int
	State                   string
	SizeBytes               *int64
	Digest                  *string
	WriteEligible           bool
	AuthoritativeNotStarted bool
	NoInFlightWriter        bool
}

// PartState 只回可核对段事实；仅 VERIFIED 带实际长度与摘要。
type PartState struct {
	UploadID  string
	PartNo    int
	State     string
	SizeBytes *int64
	Digest    *string
}

// PartPort 是段读回与单次物理写的窄端口；应答不明返回 UNKNOWN。
type PartPort interface {
	Read(ctx context.Context, q PartQuery) (PartObservation, error)
	Write(ctx context.Context, q PartQuery, body []byte) (PartObservation, error)
}

// PartUseCases 不持连接、不缓存段态，每次按原段键重新查证。
type PartUseCases struct{ port PartPort }

func NewPartUseCases(port PartPort) (*PartUseCases, error) {
	if port == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errPartShape)
	}
	return &PartUseCases{port: port}, nil
}

// Read 只读查证：非 VERIFIED 一律不带实际长度／摘要，UNKNOWN 与明确未提交分开。
func (u *PartUseCases) Read(ctx context.Context, q PartQuery) (PartState, error) {
	if err := validPartQuery(q); err != nil {
		return PartState{}, err
	}
	observed, err := u.port.Read(ctx, q)
	if err != nil {
		return PartState{}, catalogFault(err)
	}
	return partStateOf(observed), nil
}

// Upload 复核媒体类型、Content-Length、Content-Digest 与锁定段态后至多一次物理写。
func (u *PartUseCases) Upload(ctx context.Context, q PartQuery, mediaType string,
	contentLength int64, contentDigest string, body []byte) (PartState, error) {
	if err := validPartQuery(q); err != nil {
		return PartState{}, err
	}
	if err := validatePartBody(mediaType, contentLength, contentDigest, body); err != nil {
		return PartState{}, err
	}
	current, err := u.port.Read(ctx, q)
	if err != nil {
		return PartState{}, catalogFault(err)
	}
	if current.State != domain.PartPending {
		return u.writeDecision(current)
	}
	if !current.WriteEligible || !current.AuthoritativeNotStarted || !current.NoInFlightWriter {
		return partStateOf(current), specconst.Wrap(specconst.Forbidden, errPartNoEligible)
	}
	written, err := u.port.Write(ctx, q, body)
	if err != nil {
		return PartState{}, catalogFault(err)
	}
	return partStateOf(written), nil
}

// writeDecision 只让 VERIFIED 幂等返回；INTENT／UNKNOWN／其他态一律不触发第二次物理写。
func (u *PartUseCases) writeDecision(current PartObservation) (PartState, error) {
	if current.State == domain.PartVerified {
		return partStateOf(current), nil
	}
	return partStateOf(current), specconst.Wrap(specconst.ConflictState, errPartNoWrite)
}

// validPartQuery 复核可信作用域与原段键；段号必须在 1..固定段计划容量内。
func validPartQuery(q PartQuery) error {
	if !q.Scope.Valid() || q.UploadID == "" || q.PartNo < domain.ManifestFirstSlot ||
		q.PartNo > partPlanSlots {
		return specconst.Wrap(specconst.Invalid, errPartPlan)
	}
	return nil
}

// validatePartBody 按 RFC 9530 的 sha-256=:<base64>: 与锁定长度校验原字节。
func validatePartBody(mediaType string, contentLength int64, contentDigest string,
	body []byte) error {
	if mediaType != partMediaType || contentLength != int64(len(body)) {
		return specconst.Wrap(specconst.InvalidFormat, errPartShape)
	}
	if !strings.HasPrefix(contentDigest, contentDigestPrefix) ||
		!strings.HasSuffix(contentDigest, ":") {
		return specconst.Wrap(specconst.InvalidFormat, errPartShape)
	}
	encoded := strings.TrimSuffix(strings.TrimPrefix(contentDigest, contentDigestPrefix), ":")
	got, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return specconst.Wrap(specconst.InvalidFormat, errPartShape)
	}
	want, err := hex.DecodeString(strings.TrimPrefix(domain.ContentDigest(body), domain.DigestPrefix))
	if err != nil || !bytes.Equal(got, want) {
		return specconst.Wrap(specconst.Invalid, errPartDigest)
	}
	return nil
}

// partStateOf 只让 VERIFIED 携带已确认实际长度与摘要，不回显权威写资格。
func partStateOf(observed PartObservation) PartState {
	state := PartState{UploadID: observed.UploadID, PartNo: observed.PartNo,
		State: observed.State, SizeBytes: observed.SizeBytes, Digest: observed.Digest}
	if state.State != domain.PartVerified {
		state.SizeBytes, state.Digest = nil, nil
	}
	return state
}

// CommitRequest 只含 HTTP 可证的封存原键与可信作用域，不夹带自报的业务事实。
type CommitRequest struct {
	Scope        domain.Scope
	SubmissionID string
	CommitKey    string
}

// CommitFacts 是主库按原键查出的原批次事实：原 submission_key 与全段验证状态。
type CommitFacts struct {
	SubmissionKey    string
	AllPartsVerified bool
}

// OperationReceipt 是五条操作状态的可证事实；proof 与 failure_code 互斥。
type OperationReceipt struct {
	OperationID  string
	SubmissionID string
	Status       string
	ProofRef     string
	FailureCode  string
}

// OperationPort 是封存受理与原操作只读查证的窄端口；原批次事实只由权威侧给出。
type OperationPort interface {
	Original(ctx context.Context, scope domain.Scope, submissionID string) (CommitFacts, error)
	Accept(ctx context.Context, req CommitRequest) (OperationReceipt, error)
	Read(ctx context.Context, scope domain.Scope, operationID string) (OperationReceipt, error)
}

// OperationUseCases 把 202 受理与 SUCCEEDED 终态严格分开。
type OperationUseCases struct{ port OperationPort }

func NewOperationUseCases(port OperationPort) (*OperationUseCases, error) {
	if port == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errCommitShape)
	}
	return &OperationUseCases{port: port}, nil
}

// Accept 按原派生关系复核 commit_key 与全段 VERIFIED；202 不生成证明。
func (u *OperationUseCases) Accept(ctx context.Context, req CommitRequest) (OperationReceipt, error) {
	if !req.Scope.Valid() || req.SubmissionID == "" || req.CommitKey == "" {
		return OperationReceipt{}, specconst.Wrap(specconst.Missing, errCommitShape)
	}
	facts, err := u.port.Original(ctx, req.Scope, req.SubmissionID)
	if err != nil {
		return OperationReceipt{}, catalogFault(err)
	}
	expected, err := domain.DeriveCommitKey(facts.SubmissionKey)
	if err != nil || req.CommitKey != expected || !facts.AllPartsVerified {
		return OperationReceipt{}, specconst.Wrap(specconst.ConflictState, errCommitShape)
	}
	receipt, err := u.port.Accept(ctx, req)
	if err != nil {
		return OperationReceipt{}, catalogFault(err)
	}
	if receipt.Status != domain.OperationAccepted || receipt.ProofRef != "" ||
		receipt.FailureCode != "" || receipt.OperationID == "" {
		return OperationReceipt{}, specconst.Wrap(specconst.DependencyDown, errCommitShape)
	}
	return receipt, nil
}

// Read 只回权威操作状态；未知不伪造 FAILED、空证明或「未提交」结论。
func (u *OperationUseCases) Read(ctx context.Context, scope domain.Scope,
	operationID string) (OperationReceipt, error) {
	if !scope.Valid() || operationID == "" {
		return OperationReceipt{}, specconst.Wrap(specconst.Invalid, errCommitShape)
	}
	receipt, err := u.port.Read(ctx, scope, operationID)
	if err != nil {
		return OperationReceipt{}, catalogFault(err)
	}
	if !validOperationStatus(receipt.Status) {
		return OperationReceipt{}, specconst.Wrap(specconst.DependencyDown, errCommitShape)
	}
	return exclusiveReceipt(receipt), nil
}

// validOperationStatus 只认 ASA-05 的五条操作状态，其余按未确证结果失败关闭。
func validOperationStatus(status string) bool {
	switch status {
	case domain.OperationAccepted, domain.OperationVerifying, domain.OperationSucceeded,
		domain.OperationFailed, domain.OperationRecoveryRequired:
		return true
	default:
		return false
	}
}

// exclusiveReceipt 保证仅 SUCCEEDED 附 proof、仅 FAILED 附 failure_code。
func exclusiveReceipt(receipt OperationReceipt) OperationReceipt {
	if receipt.Status != domain.OperationSucceeded {
		receipt.ProofRef = ""
	}
	if receipt.Status != domain.OperationFailed {
		receipt.FailureCode = ""
	}
	return receipt
}

// FactCoordinates 是 07 的原六坐标与 evidence_use，缺一即失败关闭。
type FactCoordinates struct {
	Scope       domain.Scope
	TaskID      string
	AttemptID   string
	SourceKind  string
	ExecutionID string
	Epoch       int64
	Purpose     string
	EvidenceUse string
	Phase       string
	ProofRef    string
}

// EvidenceResult 是 FACT 原事实或 ACCEPTANCE 限时完整性证据，均不授正文或恢复许可。
type EvidenceResult struct {
	Use               string
	ProofRef          string
	EvidenceRef       string
	VersionIDs        []string
	RetentionRevision int64
	CheckedAt         string
	ExpiresAt         string
}

// EvidencePort 按原坐标与 evidence_use 只读查证，不缓存阶段证据。
type EvidencePort interface {
	Lookup(ctx context.Context, c FactCoordinates) (EvidenceResult, error)
}

// EvidenceQualification 是阶段独立在线资格核验；一个阶段的证据不跨阶段／跨档复用。
type EvidenceQualification interface {
	Verify(ctx context.Context, c FactCoordinates) error
}

// EvidenceUseCases 只做分层与排他校验，阶段资格由独立端口在线核验。
type EvidenceUseCases struct {
	port      EvidencePort
	qualifier EvidenceQualification
	phase     string
}

func NewEvidenceUseCases(port EvidencePort, qualifier EvidenceQualification,
	phase string) (*EvidenceUseCases, error) {
	if port == nil || qualifier == nil || phase == "" {
		return nil, specconst.Wrap(specconst.DependencyDown, errEvidenceShape)
	}
	return &EvidenceUseCases{port: port, qualifier: qualifier, phase: phase}, nil
}

// Lookup 校验六坐标、阶段独立资格与 proof_ref 绑定；错配不回其他证明。
func (u *EvidenceUseCases) Lookup(ctx context.Context,
	c FactCoordinates) (EvidenceResult, error) {
	if err := validateEvidenceRequest(c, u.phase); err != nil {
		return EvidenceResult{}, err
	}
	if err := u.qualifier.Verify(ctx, c); err != nil {
		return EvidenceResult{}, catalogFault(err)
	}
	result, err := u.port.Lookup(ctx, c)
	if err != nil {
		return EvidenceResult{}, catalogFault(err)
	}
	if c.ProofRef != "" && result.ProofRef != c.ProofRef {
		return EvidenceResult{}, specconst.Wrap(specconst.NotFound, errEvidenceMismatch)
	}
	if c.EvidenceUse == evidenceUseFact {
		return EvidenceResult{Use: evidenceUseFact, ProofRef: result.ProofRef}, nil
	}
	return acceptanceResult(result)
}

// validateEvidenceRequest 按 ASA-08 分类：越界不披露存在性，缺坐标不进入权威查证。
func validateEvidenceRequest(c FactCoordinates, phase string) error {
	if !c.Scope.Valid() {
		return specconst.Wrap(specconst.NotFound, errEvidenceShape)
	}
	if c.Phase != phase {
		return specconst.Wrap(specconst.Forbidden, errPhaseReused)
	}
	if c.TaskID == "" || c.AttemptID == "" || c.SourceKind == "" ||
		c.ExecutionID == "" || c.Purpose == "" || c.EvidenceUse == "" {
		return specconst.Wrap(specconst.Missing, errEvidenceShape)
	}
	if c.Epoch < 1 || (c.EvidenceUse != evidenceUseFact && c.EvidenceUse != evidenceUseAccept) {
		return specconst.Wrap(specconst.Invalid, errEvidenceShape)
	}
	if c.EvidenceUse == evidenceUseAccept && c.ProofRef == "" {
		return specconst.Wrap(specconst.Invalid, errEvidenceShape)
	}
	return nil
}

// acceptanceResult 只回限时完整性证据；缺可证锚点按未确证结果失败关闭。
func acceptanceResult(result EvidenceResult) (EvidenceResult, error) {
	if result.Use != evidenceUseAccept || result.ProofRef == "" ||
		result.EvidenceRef == "" || result.ExpiresAt == "" {
		return EvidenceResult{}, specconst.Wrap(specconst.BadUpstream, errEvidenceShape)
	}
	return result, nil
}

// CatalogFaultCodes 是 ASA-08 已登记错误分类，不自造编号。
var CatalogFaultCodes = map[string]int{
	"format": specconst.InvalidFormat, "missing": specconst.Missing,
	"invalid": specconst.Invalid, "auth": specconst.Unauthorized,
	"expired": specconst.Expired, "forbidden": specconst.Forbidden,
	"invisible": specconst.NotFound, "state": specconst.ConflictState,
	"idempotency": specconst.KeyMismatch, "rate": specconst.RateLimited,
	"quota": specconst.QuotaExhausted, "capacity": specconst.CapacityExhaust,
	"database": specconst.DatabaseDown, "policy": specconst.PolicyDown,
	"dependency": specconst.DependencyDown, "upstream": specconst.BadUpstream,
	"timeout": specconst.UpstreamTimeout,
	// 权威来源别名只映射责任域，不在此发明编号或外部副作用重试策略。
	"identity": specconst.PolicyDown, "engine": specconst.PolicyDown,
	"eligibility": specconst.DependencyDown, "visibility": specconst.DependencyDown,
	"bad_response": specconst.BadUpstream,
}

// ClassifyAuthorityFault 把身份／资格／证据端不可用映射到已登记权威故障码。
func ClassifyAuthorityFault(source string) error {
	code, ok := CatalogFaultCodes[source]
	if !ok {
		code = specconst.DependencyDown
	}
	return specconst.New(code)
}

// catalogFault 保留已有带码异常，其余收敛到 503001 并保留原因链。
func catalogFault(err error) error {
	var fault *specconst.Fault
	if errors.As(err, &fault) {
		return err
	}
	return specconst.Wrap(specconst.DatabaseDown, err)
}
