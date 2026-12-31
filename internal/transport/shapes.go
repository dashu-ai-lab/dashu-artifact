// Package transport 的可证形状窄映射：只按可信身份判档，未覆盖档位失败关闭。
package transport

import (
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// Profile 是档位标识；值来自可信服务身份与任务中心原始 claim，不由请求体选档。
type Profile string

// 仅 W1 与 BACKGROUND 在分册 1–207 有可证报文；其余档位线规未冻结。
const (
	ProfileW1         Profile = "WORKFLOW"
	ProfileBackground Profile = "BACKGROUND"
	ProfileLocal      Profile = "LOCAL"
	ProfileMultifile  Profile = "MULTIFILE"
	ProfileGeneric    Profile = "GENERIC"
	ProfileUnknown    Profile = "UNKNOWN"
)

// TrustedIdentity 由可信服务身份与任务中心原始 claim 组成，绝不取自自报身份头。
type TrustedIdentity struct {
	Service                 string
	ClaimProfile            Profile
	OriginalClaimSourceKind string
	Verified                bool
	Phase                   string
}

// ShapeRequest 是窄映射层允许观察的可证输入；不含任何示例报文或自造字段。
type ShapeRequest struct {
	Operation             string
	SourceKind            string
	ManifestSchemaVersion string
	ConditionalHeader     bool
	ExampleFieldUsed      bool
	ForeignProfileField   Profile
	Phase                 string
}

// ProvenFields 是分册 1–207 与 A0 台账投影可证的字段／状态锚点静态对照。
// 只登记可证的锚点名，不定义必填性、成功状态码、Location 格式或状态枚举。
var ProvenFields = map[Profile][]string{
	ProfileW1: {
		"submission_key", "manifest_digest", "items", "uploads",
		"operation_id", "proof_ref", "write_closure", "expected_size_bytes",
	},
	ProfileBackground: {
		"submission_key", "manifest_digest", "items", "uploads",
		"operation_id", "proof_ref", "evidence_use", "null_size_bytes",
	},
}

// ResolveProfile 只按可信服务身份与任务中心原始 claim 判档，缺省为 UNKNOWN。
func ResolveProfile(identity TrustedIdentity) Profile {
	if !identity.Verified || identity.Service == "" {
		return ProfileUnknown
	}
	switch identity.ClaimProfile {
	case ProfileW1, ProfileBackground, ProfileLocal, ProfileMultifile, ProfileGeneric:
		return identity.ClaimProfile
	default:
		return ProfileUnknown
	}
}

// ValidateShape 复核档位、坐标比对与可证形状；任何未覆盖或外推都失败关闭。
func ValidateShape(identity TrustedIdentity, req ShapeRequest) error {
	profile := ResolveProfile(identity)
	if profile == ProfileUnknown {
		return specconst.New(specconst.Unauthorized)
	}
	if req.SourceKind != identity.OriginalClaimSourceKind {
		return specconst.New(specconst.Invalid)
	}
	if req.Phase != identity.Phase {
		return specconst.New(specconst.Forbidden)
	}
	if !domain.IsCatalogOperation(req.Operation) {
		return specconst.New(specconst.NotFound)
	}
	if req.ExampleFieldUsed {
		return specconst.New(specconst.Invalid)
	}
	if _, ok := ProvenFields[profile]; !ok {
		return specconst.New(specconst.Invalid)
	}
	if req.ForeignProfileField != "" && req.ForeignProfileField != profile {
		return specconst.New(specconst.Invalid)
	}
	if req.ManifestSchemaVersion != "" {
		return specconst.New(specconst.Invalid)
	}
	if req.ConditionalHeader {
		return specconst.New(specconst.DependencyDown)
	}
	return nil
}
