// LP(x) 规范编码与原键／三类摘要派生，口径唯一取自成果技术方案 V1.0 §3.2。
// 编码、commit_key 派生与向量仍需责任域联签（ASDB-Q4），此处只实现可证算式、不宣称冻结。
package domain

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// LP(x) 的 4 字节无符号大端长度头；不用十进制冒号拼接，避免分量边界歧义。
const (
	LPLengthBytes = 4

	// KeyDomainSubmission 是创建命令的固定域，供请求摘要绑定操作域。
	KeyDomainSubmission = "artifact-submit-v1"
	keyDomain           = KeyDomainSubmission
	keyPrefix           = "artifact-submit-v1-"
	commitPrefix        = "artifact-commit-v1-"
	manifestMark        = "1"
	noParentMark        = "0"
)

// 原执行分支与用途的可证枚举，取自评审稿命名约束。
const (
	SourceKindWorkflow   = "WORKFLOW"
	SourceKindBackground = "BACKGROUND"
	SourceKindLocal      = "LOCAL"
	PurposeRelease       = "RELEASE"
	PurposeDebug         = "DEBUG"
)

// 清单项角色的冻结枚举；未知角色一律失败关闭。
const (
	ItemRoleRoot       = "ROOT_RESULT"
	ItemRolePrimary    = "PRIMARY"
	ItemRoleAttachment = "ATTACHMENT"
)

// 领域派生失败也统一为「已登记错误码 + 可安全展示描述 + 原因链」，不裸露纯文案异常。
var (
	errLPTooLong     = specconst.Wrap(specconst.InvalidFormat, errors.New("LP(x) 分量超出长度上界"))
	errCoordinateBad = specconst.Wrap(specconst.InvalidFormat, errors.New("原执行坐标或作用域不完整"))
	errManifestBad   = specconst.Wrap(specconst.InvalidFormat, errors.New("清单项或锁定策略版本不成立"))
	errBindingBad    = specconst.Wrap(specconst.InvalidFormat, errors.New("请求绑定分量不完整"))
	errKeyBad        = specconst.Wrap(specconst.InvalidFormat, errors.New("原提交键格式不成立"))
)

// LP 按固定顺序编码各分量：每个分量先写 4 字节大端字节长度，再写原 UTF-8 字节。
func LP(parts ...string) ([]byte, error) {
	var encoded []byte
	for _, part := range parts {
		raw := []byte(part)
		if uint64(len(raw)) > math.MaxUint32 {
			return nil, errLPTooLong
		}
		var head [LPLengthBytes]byte
		binary.BigEndian.PutUint32(head[:], uint32(len(raw)))
		encoded = append(encoded, head[:]...)
		encoded = append(encoded, raw...)
	}
	return encoded, nil
}

// Digest 对 LP 编码结果做 SHA-256，统一 sha256: 加 64 位小写十六进制（共 71 字符）。
func Digest(parts ...string) (string, error) {
	encoded, err := LP(parts...)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return DigestPrefix + hex.EncodeToString(sum[:]), nil
}

// ValidDigest 只接受 sha256: 加 64 位小写十六进制；空串与全零填充不是有效摘要。
func ValidDigest(value string) bool {
	if !strings.HasPrefix(value, DigestPrefix) || len(value) != DigestTotalChars {
		return false
	}
	raw := strings.TrimPrefix(value, DigestPrefix)
	if raw == strings.Repeat("0", DigestHexLength) {
		return false
	}
	_, err := hex.DecodeString(raw)
	return err == nil && strings.ToLower(raw) == raw
}

// SubmissionCoordinates 是原执行六坐标与可信作用域；员工／持有者／项目不参与派生。
type SubmissionCoordinates struct {
	Scope             Scope
	SourceKind        string
	Purpose           string
	TaskID            string
	AttemptID         string
	SourceExecutionID string
	Epoch             int64
}

// Valid 复核作用域、分支、用途与纪元；UUID 小写与 epoch 十进制文本由调用方规范化。
func (c SubmissionCoordinates) Valid() bool {
	if !c.Scope.Valid() || c.TaskID == "" || c.AttemptID == "" || c.SourceExecutionID == "" ||
		c.Epoch < 1 {
		return false
	}
	if c.SourceKind != SourceKindWorkflow && c.SourceKind != SourceKindBackground &&
		c.SourceKind != SourceKindLocal {
		return false
	}
	return c.Purpose == PurposeRelease || c.Purpose == PurposeDebug
}

// CoordinatesParts 给出稳定字段顺序的原坐标分量，供键与清单摘要共用。
func (c SubmissionCoordinates) CoordinatesParts() []string {
	return []string{c.Scope.TenantID, c.Scope.EnvironmentRef, c.SourceKind, c.Purpose,
		c.TaskID, c.AttemptID, c.SourceExecutionID, strconv.FormatInt(c.Epoch, 10)}
}

// DeriveSubmissionKey 按固定域与原坐标派生创建键；换员工／持有者／项目不产生第二键。
func DeriveSubmissionKey(c SubmissionCoordinates) (string, error) {
	if !c.Valid() {
		return "", errCoordinateBad
	}
	parts := append([]string{keyDomain}, c.CoordinatesParts()...)
	digest, err := Digest(parts...)
	if err != nil {
		return "", err
	}
	return keyPrefix + strings.TrimPrefix(digest, DigestPrefix), nil
}

// DeriveCommitKey 由原提交键固定域分隔派生（W1 待签口径），不含瞬时 token 或随机值。
func DeriveCommitKey(submissionKey string) (string, error) {
	if !ValidSubmissionKey(submissionKey) {
		return "", errKeyBad
	}
	sum := sha256.Sum256([]byte(submissionKey))
	return commitPrefix + hex.EncodeToString(sum[:]), nil
}

// ValidSubmissionKey 复核原键前缀、十六进制尾部与 ASCII 长度范围。
func ValidSubmissionKey(value string) bool {
	if !strings.HasPrefix(value, keyPrefix) ||
		len(value) < IdempotencyKeyMinBytes || len(value) > IdempotencyKeyMaxBytes {
		return false
	}
	raw := strings.TrimPrefix(value, keyPrefix)
	if len(raw) != DigestHexLength {
		return false
	}
	_, err := hex.DecodeString(raw)
	return err == nil && strings.ToLower(raw) == raw
}

// ManifestPart 是按序段计划的可证分量：段号、实际段长度与明文 SHA-256。
type ManifestPart struct {
	PartNo      int
	SizeBytes   int64
	PlainDigest string
}

// ManifestItem 是冻结清单项；父 Ref 三列须全空或全非空，策略版本由获批锁定值显式给出。
type ManifestItem struct {
	Slot             int
	DisplayName      string
	MediaType        string
	SizeBytes        int64
	ContentDigest    string
	Role             string
	Parts            []ManifestPart
	ParentArtifactID string
	ParentVersionID  string
	ParentDigest     string
}

// ManifestDigest 按固定 schema、批次坐标、稳定字段顺序与 slot 升序逐字段 LP 编码。
func ManifestDigest(policyVersion string, c SubmissionCoordinates,
	items []ManifestItem) (string, error) {
	if err := validateManifest(policyVersion, c, items); err != nil {
		return "", err
	}
	parts := append([]string{policyVersion}, c.CoordinatesParts()...)
	for _, item := range items {
		parts = append(parts, strconv.Itoa(item.Slot), item.DisplayName, item.MediaType,
			strconv.FormatInt(item.SizeBytes, 10), item.ContentDigest, item.Role)
		if item.ParentArtifactID == "" {
			parts = append(parts, noParentMark)
		} else {
			parts = append(parts, manifestMark, item.ParentArtifactID, item.ParentVersionID,
				item.ParentDigest)
		}
		parts = append(parts, strconv.Itoa(len(item.Parts)))
		for _, part := range item.Parts {
			parts = append(parts, strconv.Itoa(part.PartNo),
				strconv.FormatInt(part.SizeBytes, 10), part.PlainDigest)
		}
	}
	return Digest(parts...)
}

// RequestBinding 只含 Path、原键、规范化 Body、清单摘要与固定引用／操作域。
// 类型上不收动态认证 token、时钟、追踪头、租约续期或传输编码。
type RequestBinding struct {
	OperationDomain string
	Path            string
	Key             string
	ManifestDigest  string
	FixedRefs       []string
	NormalizedBody  string
}

// RequestDigest 绑定完整原执行／项目／策略固定引用、清单摘要及操作域后派生。
func RequestDigest(b RequestBinding) (string, error) {
	if b.OperationDomain == "" || b.Path == "" || b.Key == "" ||
		!ValidDigest(b.ManifestDigest) || b.NormalizedBody == "" {
		return "", errBindingBad
	}
	parts := []string{b.OperationDomain, b.Path, b.Key, b.ManifestDigest}
	for _, ref := range b.FixedRefs {
		if ref == "" {
			return "", errBindingBad
		}
		parts = append(parts, ref)
	}
	return Digest(append(parts, b.NormalizedBody)...)
}

// ContentDigest 是原明文字节 SHA-256，不是对象 ETag、加密摘要或压缩后摘要。
func ContentDigest(plain []byte) string {
	sum := sha256.Sum256(plain)
	return DigestPrefix + hex.EncodeToString(sum[:])
}

// validateManifest 复核锁定策略版本、坐标、slot 连续升序、角色、段计划与父 Ref 三列。
func validateManifest(policyVersion string, c SubmissionCoordinates,
	items []ManifestItem) error {
	if policyVersion == "" || !c.Valid() || len(items) == 0 {
		return errManifestBad
	}
	for index, item := range items {
		if item.Slot != index+ManifestFirstSlot || item.DisplayName == "" ||
			item.MediaType == "" || item.SizeBytes < 0 || !ValidDigest(item.ContentDigest) ||
			len(item.Parts) == 0 {
			return errManifestBad
		}
		if item.Role != ItemRoleRoot && item.Role != ItemRolePrimary &&
			item.Role != ItemRoleAttachment {
			return errManifestBad
		}
		if !validParentTriple(item) || !validParts(item.Parts) {
			return errManifestBad
		}
	}
	return nil
}

// validParentTriple 要求父 Ref 三列全空或全非空，且摘要格式有效。
func validParentTriple(item ManifestItem) bool {
	if item.ParentArtifactID == "" {
		return item.ParentVersionID == "" && item.ParentDigest == ""
	}
	return item.ParentVersionID != "" && ValidDigest(item.ParentDigest)
}

// validParts 要求段号从 1 连续升序、长度非负且段明文摘要有效。
func validParts(parts []ManifestPart) bool {
	for index, part := range parts {
		if part.PartNo != index+ManifestFirstSlot || part.SizeBytes < 0 ||
			!ValidDigest(part.PlainDigest) {
			return false
		}
	}
	return true
}
