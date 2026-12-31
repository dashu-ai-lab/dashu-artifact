// LP(x)、原键与三类摘要的表驱动正反例；固定向量与 scripts/check_lp_vectors.py 逐项一致。
package domain

import (
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

const (
	vectorLPHead      = "000000026162"
	vectorLPAmbiguous = "00000003613a62"
	vectorKey         = "artifact-submit-v1-f45540064645f5e5d1697733609c86e1b4bc5b313d3306363fb1b5901adf180a"
	vectorCommit      = "artifact-commit-v1-8c79d725a1c7d0b042692409d283ccaeeeae520218698e553a92553abf03b7ee"
	vectorManifest    = "sha256:75c5bde71582d4ef42b1a87fd57b37825cfb7b6953d1d277d7e6b2d042a64781"
	vectorRequest     = "sha256:3248fe1f8d2abafbe8f30b69d07668d1b694cbac95ccab0396dfc9a2df803843"
	vectorContent     = "sha256:924592b9b103f14f833faafb67f480691f01988aa457c0061769f58cd47311bc"
	vectorPolicy      = "policy-v1"
	vectorPath        = "/internal/v1/artifact-submissions"
	vectorBody        = `{"items":[{"slot":1}]}`
	vectorBodyBytes   = "01234567"
)

func vectorDigestA() string {
	return DigestPrefix + strings.Repeat("a", DigestHexLength)
}

func vectorCoordinates() SubmissionCoordinates {
	return SubmissionCoordinates{Scope: Scope{TenantID: "tenant-a", EnvironmentRef: "env-a"},
		SourceKind: SourceKindWorkflow, Purpose: PurposeRelease, TaskID: "task-a",
		AttemptID: "attempt-a", SourceExecutionID: "run-a", Epoch: 1}
}

func vectorItems() []ManifestItem {
	return []ManifestItem{{Slot: 1, DisplayName: "root.json", MediaType: "application/json",
		SizeBytes: 8, ContentDigest: vectorDigestA(), Role: ItemRoleRoot,
		Parts: []ManifestPart{{PartNo: 1, SizeBytes: 8, PlainDigest: vectorDigestA()}}}}
}

func vectorBinding() RequestBinding {
	return RequestBinding{OperationDomain: keyDomain, Path: vectorPath, Key: vectorKey,
		ManifestDigest: vectorManifest,
		FixedRefs:      []string{"config-ref", "policy-ref", "project-ref"},
		NormalizedBody: vectorBody}
}

func TestLPVectors(t *testing.T) {
	head, err := LP("ab")
	if err != nil {
		t.Fatalf("LP 编码失败: %v", err)
	}
	ambiguous, err := LP("a:b")
	if err != nil {
		t.Fatalf("LP 编码失败: %v", err)
	}
	key, err := DeriveSubmissionKey(vectorCoordinates())
	if err != nil {
		t.Fatalf("派生创建键失败: %v", err)
	}
	commit, err := DeriveCommitKey(key)
	if err != nil {
		t.Fatalf("派生封存键失败: %v", err)
	}
	manifest, err := ManifestDigest(vectorPolicy, vectorCoordinates(), vectorItems())
	if err != nil {
		t.Fatalf("派生清单摘要失败: %v", err)
	}
	binding := vectorBinding()
	binding.Key, binding.ManifestDigest = key, manifest
	request, err := RequestDigest(binding)
	if err != nil {
		t.Fatalf("派生请求摘要失败: %v", err)
	}
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"lp_head_ab", hex.EncodeToString(head), vectorLPHead},
		{"lp_ambiguous", hex.EncodeToString(ambiguous), vectorLPAmbiguous},
		{"submission_key", key, vectorKey},
		{"commit_key", commit, vectorCommit},
		{"manifest_digest", manifest, vectorManifest},
		{"request_digest", request, vectorRequest},
		{"content_digest", ContentDigest([]byte(vectorBodyBytes)), vectorContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Fatalf("跨语言向量不一致: got=%s want=%s", tc.got, tc.want)
			}
		})
	}
}

func TestLPEncodingBoundaries(t *testing.T) {
	head, err := LP("ab", "c")
	if err != nil {
		t.Fatalf("LP 编码失败: %v", err)
	}
	if hex.EncodeToString(head) != "0000000261620000000163" {
		t.Fatalf("多分量未按 4 字节大端长度逐项编码: %x", head)
	}
	unicode, err := LP("键")
	if err != nil {
		t.Fatalf("LP 编码失败: %v", err)
	}
	if hex.EncodeToString(unicode)[:8] != "00000003" {
		t.Fatalf("长度按 UTF-8 字节计: %x", unicode)
	}
	if digest, err := Digest("ab", "c"); err != nil || !ValidDigest(digest) ||
		len(digest) != DigestTotalChars {
		t.Fatalf("摘要须是 71 字符 sha256: 格式: %s err=%v", digest, err)
	}
}

func TestDeriveKeyComponents(t *testing.T) {
	base, err := DeriveSubmissionKey(vectorCoordinates())
	if err != nil || base != vectorKey {
		t.Fatalf("基准键不符: %s err=%v", base, err)
	}
	if !ValidSubmissionKey(base) || len(base) < IdempotencyKeyMinBytes ||
		len(base) > IdempotencyKeyMaxBytes {
		t.Fatalf("创建键格式或长度不成立: %s", base)
	}
	cases := []struct {
		name   string
		mutate func(*SubmissionCoordinates)
	}{
		{"租户", func(c *SubmissionCoordinates) { c.Scope.TenantID = "other" }},
		{"环境", func(c *SubmissionCoordinates) { c.Scope.EnvironmentRef = "other" }},
		{"分支", func(c *SubmissionCoordinates) { c.SourceKind = SourceKindBackground }},
		{"用途", func(c *SubmissionCoordinates) { c.Purpose = PurposeDebug }},
		{"任务", func(c *SubmissionCoordinates) { c.TaskID = "other" }},
		{"尝试", func(c *SubmissionCoordinates) { c.AttemptID = "other" }},
		{"原执行", func(c *SubmissionCoordinates) { c.SourceExecutionID = "other" }},
		{"纪元", func(c *SubmissionCoordinates) { c.Epoch++ }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changed := vectorCoordinates()
			tc.mutate(&changed)
			got, err := DeriveSubmissionKey(changed)
			if err != nil || got == base {
				t.Fatalf("派生键未绑定 %s: %s err=%v", tc.name, got, err)
			}
		})
	}
	invalid := vectorCoordinates()
	invalid.Scope.TenantID = ""
	if _, err = DeriveSubmissionKey(invalid); !hasFaultCode(err, specconst.InvalidFormat) {
		t.Fatalf("缺作用域须带错误码与描述失败关闭: %v", err)
	}
}

func TestCommitKeyDomainSeparation(t *testing.T) {
	commit, err := DeriveCommitKey(vectorKey)
	if err != nil || commit != vectorCommit {
		t.Fatalf("封存键派生不符: %s err=%v", commit, err)
	}
	again, err := DeriveCommitKey(vectorKey)
	if err != nil || again != commit {
		t.Fatal("封存键须稳定，不含瞬时 token 或随机值")
	}
	if commit == vectorKey || !strings.HasPrefix(commit, commitPrefix) ||
		len(commit) != len(vectorKey) {
		t.Fatalf("封存键须固定域分隔: %s", commit)
	}
	if _, err = DeriveCommitKey("self-made-key"); !hasFaultCode(err, specconst.InvalidFormat) {
		t.Fatalf("非原派生键须带错误码与描述拒绝: %v", err)
	}
}

func TestDigestDivision(t *testing.T) {
	binding := vectorBinding()
	request, err := RequestDigest(binding)
	if err != nil {
		t.Fatalf("请求摘要派生失败: %v", err)
	}
	if request == vectorManifest || request == vectorContent ||
		vectorManifest == vectorContent {
		t.Fatal("清单、请求、内容三类摘要不得互代")
	}
	typ := reflect.TypeOf(RequestBinding{})
	for i := 0; i < typ.NumField(); i++ {
		name := strings.ToLower(typ.Field(i).Name)
		for _, forbidden := range []string{"token", "clock", "trace", "authorization", "date"} {
			if strings.Contains(name, forbidden) {
				t.Fatalf("动态字段不得进入业务摘要: %s", name)
			}
		}
	}
	again, err := RequestDigest(binding)
	if err != nil || again != request {
		t.Fatal("同一绑定不得因时钟或追踪变化而改变摘要")
	}
	cases := []struct {
		name   string
		mutate func(*RequestBinding)
	}{
		{"Path", func(b *RequestBinding) { b.Path = "/other" }},
		{"原键", func(b *RequestBinding) { b.Key = "other" }},
		{"清单摘要", func(b *RequestBinding) {
			b.ManifestDigest = DigestPrefix + strings.Repeat("b", DigestHexLength)
		}},
		{"固定引用", func(b *RequestBinding) { b.FixedRefs = []string{"other"} }},
		{"规范化 Body", func(b *RequestBinding) { b.NormalizedBody = "{}" }},
		{"操作域", func(b *RequestBinding) { b.OperationDomain = "other" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changed := vectorBinding()
			tc.mutate(&changed)
			got, err := RequestDigest(changed)
			if err != nil || got == request {
				t.Fatalf("请求摘要未绑定 %s: %s err=%v", tc.name, got, err)
			}
		})
	}
}

func TestManifestAndDigestValidation(t *testing.T) {
	cases := []struct {
		name    string
		policy  string
		items   func() []ManifestItem
		binding func() RequestBinding
	}{
		{"缺策略版本", "", vectorItems, vectorBinding},
		{"slot 不连续", vectorPolicy, func() []ManifestItem {
			items := vectorItems()
			items[0].Slot = 2
			return items
		}, vectorBinding},
		{"父 Ref 不完整", vectorPolicy, func() []ManifestItem {
			items := vectorItems()
			items[0].ParentArtifactID = "parent"
			return items
		}, vectorBinding},
		{"段号不连续", vectorPolicy, func() []ManifestItem {
			items := vectorItems()
			items[0].Parts[0].PartNo = 2
			return items
		}, vectorBinding},
		{"全零内容摘要", vectorPolicy, func() []ManifestItem {
			items := vectorItems()
			items[0].ContentDigest = DigestPrefix + strings.Repeat("0", DigestHexLength)
			return items
		}, vectorBinding},
		{"空固定引用", vectorPolicy, vectorItems, func() RequestBinding {
			b := vectorBinding()
			b.FixedRefs = []string{""}
			return b
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ManifestDigest(tc.policy, vectorCoordinates(), tc.items())
			if err == nil {
				_, err = RequestDigest(tc.binding())
			}
			var fault *specconst.Fault
			if !errors.As(err, &fault) || !strings.Contains(err.Error(), "400001") ||
				!strings.Contains(err.Error(), fault.Message()) {
				t.Fatalf("须带错误码与描述失败关闭: %v", err)
			}
		})
	}
}

func hasFaultCode(err error, code int) bool {
	var fault *specconst.Fault
	return errors.As(err, &fault) && fault.Code() == code &&
		strings.Contains(err.Error(), fault.Message())
}
