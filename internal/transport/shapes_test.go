package transport

import (
	"os"
	"regexp"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// identityOf 构造某档位的可信身份，源类型只作原六坐标比对。
func identityOf(profile Profile) TrustedIdentity {
	return TrustedIdentity{
		Service: "placeholder-caller", ClaimProfile: profile,
		OriginalClaimSourceKind: string(profile), Verified: true,
		Phase: "placeholder-phase:" + string(profile),
	}
}

// requestOf 构造与可信身份一致的最小可证请求。
func requestOf(profile Profile) ShapeRequest {
	return ShapeRequest{
		Operation:  domain.CatalogOperations[0],
		SourceKind: string(profile), Phase: "placeholder-phase:" + string(profile),
	}
}

// TestValidateShape 表驱动复核未覆盖档位、示例字段、未知版本、条件头与跨档外推。
func TestValidateShape(t *testing.T) {
	cases := []struct {
		name    string
		profile Profile
		mutate  func(*ShapeRequest, *TrustedIdentity)
		want    int
	}{
		{"W1 主路径", ProfileW1, func(*ShapeRequest, *TrustedIdentity) {}, 0},
		{"BACKGROUND 主路径", ProfileBackground, func(*ShapeRequest, *TrustedIdentity) {}, 0},
		{"通用档位", ProfileGeneric, func(*ShapeRequest, *TrustedIdentity) {}, specconst.Invalid},
		{"LOCAL 档位", ProfileLocal, func(*ShapeRequest, *TrustedIdentity) {}, specconst.Invalid},
		{"多文件档位", ProfileMultifile, func(*ShapeRequest, *TrustedIdentity) {}, specconst.Invalid},
		{"示例报文字段误用", ProfileW1,
			func(r *ShapeRequest, _ *TrustedIdentity) { r.ExampleFieldUsed = true }, specconst.Invalid},
		{"manifest_schema_version 未知值", ProfileW1,
			func(r *ShapeRequest, _ *TrustedIdentity) { r.ManifestSchemaVersion = "1" }, specconst.Invalid},
		{"条件头未冻结", ProfileW1,
			func(r *ShapeRequest, _ *TrustedIdentity) { r.ConditionalHeader = true },
			specconst.DependencyDown},
		{"source_kind 不匹配", ProfileW1,
			func(r *ShapeRequest, _ *TrustedIdentity) { r.SourceKind = "BACKGROUND" }, specconst.Invalid},
		{"跨档外推形状", ProfileBackground,
			func(r *ShapeRequest, _ *TrustedIdentity) { r.ForeignProfileField = ProfileW1 },
			specconst.Invalid},
		{"自报档位", ProfileW1,
			func(_ *ShapeRequest, i *TrustedIdentity) { i.Verified = false }, specconst.Unauthorized},
		{"阶段证据复用", ProfileW1,
			func(r *ShapeRequest, _ *TrustedIdentity) { r.Phase = "create-phase" }, specconst.Forbidden},
		{"非目录候选操作", ProfileW1,
			func(r *ShapeRequest, _ *TrustedIdentity) {
				r.Operation = domain.CandidateOperations[0]
			}, specconst.NotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, identity := requestOf(tc.profile), identityOf(tc.profile)
			tc.mutate(&req, &identity)
			err := ValidateShape(identity, req)
			if tc.want == 0 {
				if err != nil {
					t.Fatalf("主路径不应拒绝: %v", err)
				}
				return
			}
			fault, ok := err.(*specconst.Fault)
			if !ok || fault.Code() != tc.want {
				t.Fatalf("错误码不符: %v，期望 %d", err, tc.want)
			}
		})
	}
}

// TestStaticShapeContrast 静态对照：只有两档有可证形状，且无自造字段／码／状态。
func TestStaticShapeContrast(t *testing.T) {
	t.Run("档位线规不合并", func(t *testing.T) {
		if len(ProvenFields) != 2 {
			t.Fatalf("可证档位 %d 个，期望 2", len(ProvenFields))
		}
		for profile := range ProvenFields {
			if profile != ProfileW1 && profile != ProfileBackground {
				t.Fatalf("未冻结档位 %s 不应有可证形状", profile)
			}
		}
	})
	t.Run("静态对照与 14 项目录", func(t *testing.T) {
		allowed := map[string]bool{
			"submission_key": true, "manifest_digest": true, "items": true,
			"uploads": true, "operation_id": true, "proof_ref": true,
			"write_closure": true, "expected_size_bytes": true,
			"evidence_use": true, "null_size_bytes": true,
		}
		for profile, fields := range ProvenFields {
			for _, field := range fields {
				if !allowed[field] {
					t.Fatalf("%s 出现清单外字段 %s", profile, field)
				}
			}
		}
		if len(domain.CatalogOperations) != domain.CatalogOperationCount {
			t.Fatal("目录数与具名常量不一致")
		}
	})
	t.Run("无自造编号与响应形状", func(t *testing.T) {
		raw, err := os.ReadFile("shapes.go")
		if err != nil {
			t.Fatalf("读取窄映射失败: %v", err)
		}
		var body []byte
		for _, line := range regexp.MustCompile(`\r?\n`).Split(string(raw), -1) {
			if !regexp.MustCompile(`^\s*//`).MatchString(line) {
				body = append(body, []byte(line+"\n")...)
			}
		}
		code := regexp.MustCompile(`\b[45][0-9]{5}\b`)
		if code.Match(body) {
			t.Fatal("窄映射层出现硬编码六位码")
		}
		for _, token := range []string{"Location", "json:\"", "required", "StatusCreated",
			"artifact-service.openapi.draft.yaml"} {
			if regexp.MustCompile(regexp.QuoteMeta(token)).Match(body) {
				t.Fatalf("窄映射层出现自造形状或冻结基线 %s", token)
			}
		}
	})
	t.Run("评审稿不作冻结基线", func(t *testing.T) {
		body, err := os.ReadFile("../../docs/contract-baseline.md")
		if err != nil {
			t.Fatalf("读取静态对照失败: %v", err)
		}
		if !regexp.MustCompile("JOINT_REVIEW_REQUIRED").Match(body) {
			t.Fatal("静态对照缺评审稿状态登记")
		}
	})
}
