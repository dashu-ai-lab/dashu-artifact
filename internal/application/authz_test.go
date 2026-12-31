package application

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// occupiedRules 构造 14 项占位规则；取值仅为测试夹具，不作为已签发受众或动作。
func occupiedRules() []OperationRule {
	rules := make([]OperationRule, 0, len(domain.CatalogOperations))
	for _, name := range domain.CatalogOperations {
		rules = append(rules, OperationRule{
			Operation: name, Audience: "placeholder-audience",
			Callers: []string{"placeholder-caller"}, Action: "placeholder-action",
			ObjectScope: "placeholder-scope", Phase: "placeholder-phase",
		})
	}
	return rules
}

// grantOf 构造与占位规则匹配的一次阶段证据。
func grantOf(operation string) Grant {
	return TrustedGrant("placeholder-caller", "placeholder-audience",
		"placeholder-action", "placeholder-scope", "placeholder-phase", operation, 900, true)
}

// TestTableValidation 表驱动复核缺受众、空白名单、缺操作与候选登记的拒绝启动。
func TestTableValidation(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func([]OperationRule) []OperationRule
		wantErr bool
	}{
		{"完整 14 项", func(r []OperationRule) []OperationRule { return r }, false},
		{"缺受众", func(r []OperationRule) []OperationRule {
			r[0].Audience = ""
			return r
		}, true},
		{"空白名单", func(r []OperationRule) []OperationRule {
			r[0].Callers = nil
			return r
		}, true},
		{"缺动作", func(r []OperationRule) []OperationRule {
			r[0].Action = ""
			return r
		}, true},
		{"缺操作", func(r []OperationRule) []OperationRule { return r[1:] }, true},
		{"登记候选", func(r []OperationRule) []OperationRule {
			return append(r, OperationRule{Operation: domain.CandidateOperations[0]})
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewAuthzTable(tc.mutate(occupiedRules()))
			if (err != nil) != tc.wantErr {
				t.Fatalf("校验结果 %v，期望失败=%v", err, tc.wantErr)
			}
		})
	}
}

// TestAuthorize 表驱动复核跨受众、旧阶段证据、自报头与追踪头不参与授权。
func TestAuthorize(t *testing.T) {
	table, err := NewAuthzTable(occupiedRules())
	if err != nil {
		t.Fatalf("装配规则表失败: %v", err)
	}
	operation := domain.CatalogOperations[0]
	cases := []struct {
		name    string
		change  func(*Grant)
		headers map[string]string
		want    int
	}{
		{"主路径", func(*Grant) {}, nil, 0},
		{"同监听跨受众调用", func(g *Grant) { g.Audience = "bff-audience" }, nil, specconst.Forbidden},
		{"未知服务", func(g *Grant) { g.Service = "other-service" }, nil, specconst.Forbidden},
		{"动作不符", func(g *Grant) { g.Action = "other-action" }, nil, specconst.Forbidden},
		{"对象范围不符", func(g *Grant) { g.ObjectScope = "other-scope" }, nil, specconst.Forbidden},
		{"旧阶段证据复用", func(g *Grant) { g.Phase = "create-phase" }, nil, specconst.Forbidden},
		{"跨操作复用", func(g *Grant) { g.Operation = domain.CatalogOperations[1] }, nil, specconst.Forbidden},
		{"未验证身份", func(g *Grant) { g.Verified = false }, nil, specconst.Unauthorized},
		{"凭据过期", func(g *Grant) { g.ExpiresAt = 10 }, nil, specconst.Expired},
		{"自报身份头与追踪头", func(*Grant) {}, map[string]string{
			"X-Dashu-Service": "placeholder-caller", "X-Tenant-Id": "other",
			"traceparent": "00-0123456789abcdef0123456789abcdef-0123456789abcdef-00",
		}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 请求头Fixture仅用于证明授权输入不取自请求对象。
			req := httptest.NewRequest(http.MethodPost, "/internal/v1/artifact-submissions", nil)
			for key, value := range tc.headers {
				req.Header.Set(key, value)
			}
			grant := grantOf(operation)
			tc.change(&grant)
			err := table.Authorize(operation, grant, 100)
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
	t.Run("非目录操作拒绝", func(t *testing.T) {
		if err := table.Authorize(domain.CandidateOperations[0], grantOf(operation), 100); err == nil {
			t.Fatal("候选操作不应进入规则表")
		}
	})
}
