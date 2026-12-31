// AAD 绑定与长度前缀编码的表驱动正反例，不依赖数据库或网络。
package application

import (
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

const (
	aadTenant  = "aad-tenant"
	aadEnv     = "aad-env"
	aadBatch   = "aad-submission"
	aadUpload  = "aad-upload"
	aadPrivate = "aad-private-key"
	aadNonce   = "aad-nonce"
	aadVersion = "aad-key-version"
	aadBytes   = 128
	aadHexLen  = 64
)

func aadDigest() string {
	return domain.DigestPrefix + strings.Repeat("a", aadHexLen)
}

func aadFact() AADFact {
	return AADFact{Key: ContentKey{
		Scope:        domain.Scope{TenantID: aadTenant, EnvironmentRef: aadEnv},
		SubmissionID: aadBatch, Slot: domain.ManifestFirstSlot, UploadID: aadUpload,
		PartNo: domain.ManifestFirstSlot, PrivateKey: aadPrivate,
	}, StorageKind: domain.StorageKindObject, Nonce: aadNonce, KeyVersionRef: aadVersion,
		ExpectedBytes: aadBytes, PlainDigest: aadDigest()}
}

func TestBindAADFormat(t *testing.T) {
	got, err := BindAAD(aadFact())
	if err != nil {
		t.Fatalf("AAD 绑定失败: %v", err)
	}
	if len(got) != domain.DigestTotalChars || !strings.HasPrefix(got, domain.DigestPrefix) {
		t.Fatalf("AAD 摘要格式不符: %s", got)
	}
	again, err := BindAAD(aadFact())
	if err != nil || again != got {
		t.Fatalf("AAD 绑定不稳定: %s / %s err=%v", got, again, err)
	}
	encoded, err := domain.LP("ab")
	if err != nil || hex.EncodeToString(encoded) != "000000026162" {
		t.Fatalf("AAD 须与领域 LP(x) 同编码: %x err=%v", encoded, err)
	}
}

func TestBindAADComponents(t *testing.T) {
	base, err := BindAAD(aadFact())
	if err != nil {
		t.Fatalf("基准 AAD 绑定失败: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*AADFact)
	}{
		{"租户", func(f *AADFact) { f.Key.Scope.TenantID = "other" }},
		{"环境", func(f *AADFact) { f.Key.Scope.EnvironmentRef = "other" }},
		{"批次", func(f *AADFact) { f.Key.SubmissionID = "other" }},
		{"清单槽", func(f *AADFact) { f.Key.Slot++ }},
		{"上传标识", func(f *AADFact) { f.Key.UploadID = "other" }},
		{"段号", func(f *AADFact) { f.Key.PartNo++ }},
		{"私有键", func(f *AADFact) { f.Key.PrivateKey = "other" }},
		{"存储分支", func(f *AADFact) { f.StorageKind = domain.StorageKindInline }},
		{"段 nonce", func(f *AADFact) { f.Nonce = "other" }},
		{"密钥版本", func(f *AADFact) { f.KeyVersionRef = "other" }},
		{"期望长度", func(f *AADFact) { f.ExpectedBytes++ }},
		{"明文摘要", func(f *AADFact) { f.PlainDigest = domain.DigestPrefix + strings.Repeat("b", aadHexLen) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changed := aadFact()
			tc.mutate(&changed)
			got, err := BindAAD(changed)
			if err != nil || got == base {
				t.Fatalf("AAD 未绑定 %s: %s err=%v", tc.name, got, err)
			}
		})
	}
}

func TestBindAADRejectsUnknownOrZero(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*AADFact)
	}{
		{"空作用域", func(f *AADFact) { f.Key.Scope.TenantID = "" }},
		{"空私有键", func(f *AADFact) { f.Key.PrivateKey = "" }},
		{"空 nonce", func(f *AADFact) { f.Nonce = "" }},
		{"空密钥版本", func(f *AADFact) { f.KeyVersionRef = "" }},
		{"零槽号", func(f *AADFact) { f.Key.Slot = 0 }},
		{"零段号", func(f *AADFact) { f.Key.PartNo = 0 }},
		{"负长度", func(f *AADFact) { f.ExpectedBytes = -1 }},
		{"空摘要", func(f *AADFact) { f.PlainDigest = "" }},
		{"全零摘要", func(f *AADFact) {
			f.PlainDigest = domain.DigestPrefix + strings.Repeat("0", aadHexLen)
		}},
		{"大写摘要", func(f *AADFact) { f.PlainDigest = strings.ToUpper(aadDigest()) }},
		{"未知分支", func(f *AADFact) { f.StorageKind = "UNKNOWN" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changed := aadFact()
			tc.mutate(&changed)
			_, err := BindAAD(changed)
			var fault *specconst.Fault
			if !errors.As(err, &fault) || fault.Code() != specconst.Invalid {
				t.Fatalf("未知或零值应失败关闭: %v", err)
			}
			if !strings.Contains(err.Error(), "400003") || !strings.Contains(err.Error(), fault.Message()) {
				t.Fatal("异常须同时带错误码与错误描述")
			}
		})
	}
}
