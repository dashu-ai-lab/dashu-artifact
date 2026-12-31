// ACA-01／ACA-02／ACA-03／ACA-04 的用例边界：逐次验权、全文／单 Range 与流内复查。
// 票据 URL 不是可转让凭据；不签预签名直链、不重定向、不按时间或路径推断对象。
package application

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

var (
	errContentShape  = errors.New("内容入口票据、版本或设备绑定不成立")
	errContentRange  = errors.New("多段或越界 Range 按已登记协议例外拒绝")
	errRecheckBudget = errors.New("复查预算未冻结，不得静默放宽为不限量发送")
)

// 内容响应的已登记状态与强 ETag 绑定；不新增条件状态或错误码。
const (
	ContentStatusFull    = 200
	ContentStatusPartial = 206
	contentRangeUnit     = "bytes="
	contentRangePrefix   = "bytes "
	conditionalPending   = "条件头／416 协议例外待联合冻结"
)

// safeMediaTypes 是允许名单内的安全媒体类型，不夹带对象定位或供应商报文。
var safeMediaTypes = map[string]bool{
	"application/octet-stream": true, "text/plain": true,
	"application/pdf": true, "image/png": true,
}

// ContentAccessRequest 是每次 GET／HEAD／单 Range 都必须验权的入站锚点。
type ContentAccessRequest struct {
	Scope       domain.Scope
	TicketID    string
	SessionRef  string
	DeviceRef   string
	VersionID   string
	Digest      string
	Method      string
	RangeHeader string
	Conditional bool
}

// ContentGrant 是权威逐次验权结果，不含 URL、对象键或路径。
type ContentGrant struct {
	VersionID       string
	Digest          string
	Action          string
	ETag            string
	SizeBytes       int64
	MediaType       string
	AttachmentName  string
	ExpiresAt       int64
	Now             int64
	PlatformSession bool
	DeviceProof     bool
	SourceAllowed   bool
	RecheckBytes    int64
	RecheckMillis   int64
}

// ContentPlan 是逐次验权后的响应计划；HEAD 与 GET 共用同一套核验。
type ContentPlan struct {
	Status          int
	Head            bool
	ContentLength   int64
	ContentRange    string
	ETag            string
	MediaType       string
	AttachmentName  string
	Start           int64
	Length          int64
	RecheckBytes    int64
	RecheckMillis   int64
	ProtocolPending string
}

// StreamRecord 是流内复查如实记录的最大检测间隔与已交付量。
type StreamRecord struct {
	DeliveredBytes       int64
	MaxDetectionInterval int64
	StoppedByRevocation  bool
}

// ContentBinding 是票据绑定的确切 Ref 与平台会话，由可信上下文注入而非请求自报。
type ContentBinding struct {
	VersionID  string
	Digest     string
	SessionRef string
}

// ContentBytesPort 是受管加密侧／私有对象的窄读取分面，不传 URL、桶名或路径。
type ContentBytesPort interface {
	Read(ctx context.Context, ticketID, versionID string, start, length int64) ([]byte, error)
}

// ContentAccessPort 分离逐次验权与流内复查，两者都不缓存权限或旧票据。
type ContentAccessPort interface {
	Authorize(ctx context.Context, req ContentAccessRequest) (ContentGrant, error)
	Recheck(ctx context.Context, req ContentAccessRequest, delivered int64) error
}

// ContentAccessUseCases 不按 head 选版本、不以旧票据或已验证缓存替代逐次核验。
type ContentAccessUseCases struct{ port ContentAccessPort }

func NewContentAccessUseCases(port ContentAccessPort) (*ContentAccessUseCases, error) {
	if port == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errContentShape)
	}
	return &ContentAccessUseCases{port: port}, nil
}

// Open 每次请求先验权，再给出全文／单 Range 计划；协议例外冻结前失败关闭。
func (u *ContentAccessUseCases) Open(ctx context.Context,
	req ContentAccessRequest) (ContentPlan, error) {
	if err := validContentRequest(req); err != nil {
		return ContentPlan{}, err
	}
	grant, err := u.port.Authorize(ctx, req)
	if err != nil {
		return ContentPlan{}, catalogFault(err)
	}
	if err = validContentGrant(grant, req); err != nil {
		return ContentPlan{}, err
	}
	plan := ContentPlan{Status: ContentStatusFull, Head: req.Method == "HEAD",
		ETag: grant.ETag, MediaType: grant.MediaType, AttachmentName: grant.AttachmentName,
		ContentLength: grant.SizeBytes, Start: 0, Length: grant.SizeBytes,
		RecheckBytes: grant.RecheckBytes, RecheckMillis: grant.RecheckMillis,
		ProtocolPending: conditionalPending}
	if req.Conditional {
		return ContentPlan{}, specconst.Wrap(specconst.Invalid, errContentRange)
	}
	if err = applyRange(req.RangeHeader, &plan, grant.SizeBytes); err != nil {
		return ContentPlan{}, err
	}
	return plan, nil
}

// Stream 按冻结复查预算逐段复核并交付；撤权在下一复查边界停发并如实记录已交付量。
func (u *ContentAccessUseCases) Stream(ctx context.Context, req ContentAccessRequest,
	plan ContentPlan, send func(start, length int64) error) (StreamRecord, error) {
	record := StreamRecord{MaxDetectionInterval: plan.RecheckMillis}
	for delivered := int64(0); delivered < plan.Length; {
		if err := u.port.Recheck(ctx, req, delivered); err != nil {
			record.StoppedByRevocation = true
			return record, catalogFault(err)
		}
		chunk := plan.RecheckBytes
		if remaining := plan.Length - delivered; chunk > remaining {
			chunk = remaining
		}
		if err := send(plan.Start+delivered, chunk); err != nil {
			return record, catalogFault(err)
		}
		delivered += chunk
		record.DeliveredBytes = delivered
	}
	return record, nil
}

// validContentRequest 复核票据、平台会话、设备证明、确切 Ref 与方法。
func validContentRequest(req ContentAccessRequest) error {
	if !req.Scope.Valid() || req.TicketID == "" || req.SessionRef == "" ||
		req.DeviceRef == "" || req.VersionID == "" || !domain.ValidDigest(req.Digest) ||
		(req.Method != "GET" && req.Method != "HEAD") {
		return specconst.Wrap(specconst.Unauthorized, errContentShape)
	}
	return nil
}

// validContentGrant 复核绑定、时效、来源／设备、强 ETag、安全媒体类型与复查预算。
func validContentGrant(grant ContentGrant, req ContentAccessRequest) error {
	if !grant.PlatformSession || !grant.DeviceProof || !grant.SourceAllowed ||
		grant.VersionID != req.VersionID || grant.Digest != req.Digest ||
		grant.ExpiresAt <= grant.Now || grant.SizeBytes <= 0 {
		return specconst.Wrap(specconst.Forbidden, errContentShape)
	}
	if grant.Action != domain.TicketActionRead && grant.Action != domain.TicketActionDownload {
		return specconst.Wrap(specconst.Forbidden, errContentShape)
	}
	if !strings.HasPrefix(grant.ETag, `"`) || !strings.HasSuffix(grant.ETag, `"`) ||
		!safeMediaTypes[grant.MediaType] || !safeAttachment(grant.AttachmentName) {
		return specconst.Wrap(specconst.DependencyDown, errContentShape)
	}
	if grant.RecheckBytes <= domain.StreamRecheckBudgetUnset ||
		grant.RecheckMillis <= domain.StreamRecheckBudgetUnset {
		return specconst.Wrap(specconst.DependencyDown, errRecheckBudget)
	}
	return nil
}

// safeAttachment 只接受受控附件名，拒绝路径分隔符、遍历与空名。
func safeAttachment(name string) bool {
	return name != "" && !strings.ContainsAny(name, `/\`) && !strings.Contains(name, "..")
}

// applyRange 只接受单一合法范围；多段、越界或 HEAD-Range 一律按已登记例外拒绝。
func applyRange(header string, plan *ContentPlan, size int64) error {
	if header == "" {
		return nil
	}
	if plan.Head || !strings.HasPrefix(header, contentRangeUnit) ||
		strings.Contains(header, ",") {
		return specconst.Wrap(specconst.Invalid, errContentRange)
	}
	parts := strings.Split(strings.TrimPrefix(header, contentRangeUnit), "-")
	if len(parts) != 2 {
		return specconst.Wrap(specconst.Invalid, errContentRange)
	}
	start, end, ok := parseRangeBounds(parts[0], parts[1], size)
	if !ok {
		return specconst.Wrap(specconst.Invalid, errContentRange)
	}
	plan.Status = ContentStatusPartial
	plan.Start, plan.Length = start, end-start+1
	plan.ContentLength = plan.Length
	plan.ContentRange = contentRangePrefix + strconv.FormatInt(start, 10) + "-" +
		strconv.FormatInt(end, 10) + "/" + strconv.FormatInt(size, 10)
	return nil
}

// parseRangeBounds 只接受闭合单范围；后缀范围、空端或越界都拒绝且不回显对象大小。
func parseRangeBounds(first, second string, size int64) (int64, int64, bool) {
	if first == "" || second == "" {
		return 0, 0, false
	}
	start, err := strconv.ParseInt(first, 10, 64)
	if err != nil || start < 0 {
		return 0, 0, false
	}
	end, err := strconv.ParseInt(second, 10, 64)
	if err != nil || end < start || end >= size {
		return 0, 0, false
	}
	return start, end, true
}
