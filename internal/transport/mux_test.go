package transport

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// testAuthz 构造 14 项占位规则表，测试不硬编码已签发受众或动作值。
func testAuthz(t *testing.T) *application.AuthzTable {
	t.Helper()
	rules := make([]application.OperationRule, 0, len(domain.CatalogOperations))
	for _, operation := range domain.CatalogOperations {
		rules = append(rules, application.OperationRule{
			Operation: operation, Audience: "placeholder-audience",
			Callers: []string{"placeholder-caller"}, Action: "placeholder-action",
			ObjectScope: "placeholder-scope", Phase: "placeholder-phase",
		})
	}
	table, err := application.NewAuthzTable(rules)
	if err != nil {
		t.Fatalf("构造规则表失败: %v", err)
	}
	return table
}

// testDeps 用指定可用性构造七个分面，测试不接触任何真实外部依赖。
func testDeps(kinds map[application.PortKind]bool) application.Dependencies {
	adapter := func(kind application.PortKind) infrastructure.Adapter {
		return infrastructure.NewAdapter(kind, kinds[kind])
	}
	return application.Dependencies{
		Database:        adapter(application.PortDatabase),
		ObjectStore:     adapter(application.PortObjectStore),
		KeyManagement:   adapter(application.PortKeyManagement),
		Identity:        adapter(application.PortIdentity),
		TaskEligibility: adapter(application.PortTaskEligibility),
		TaskVisibility:  adapter(application.PortTaskVisibility),
		EngineProof:     adapter(application.PortEngineProof),
	}
}

// allFacets 返回指定可用性集合，未列出的分面保持不可用。
func allFacets(available bool) map[application.PortKind]bool {
	kinds := map[application.PortKind]bool{}
	for _, kind := range application.RequiredPortKinds() {
		kinds[kind] = available
	}
	return kinds
}

// TestUnknownRoute 表驱动复核目录注册前的失败关闭与公共响应头。
func TestUnknownRoute(t *testing.T) {
	useCases, err := application.NewUseCases(infrastructure.SystemClock{}, testDeps(allFacets(true)))
	if err != nil {
		t.Fatalf("装配失败: %v", err)
	}
	handler, err := NewMux(Options{UseCases: useCases, Authz: testAuthz(t)})
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	cases := []struct {
		name   string
		method string
		path   string
	}{
		{"未知内部路径", http.MethodGet, "/internal/v1/unknown"},
		{"候选默认不可达", http.MethodPut, "/internal/v1/artifact-acceptance-holds/a_1"},
		{"内容目录未注入用例", http.MethodGet, "/api/v1/artifact-access/t_1/content"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			var env platform.Envelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("解析信封失败: %v", err)
			}
			if env.Data != nil {
				t.Fatalf("失败关闭不应带 data: %+v", env)
			}
			wantCode := specconst.NotFound
			wantStatus := http.StatusNotFound
			if tc.name == "内容目录未注入用例" {
				wantCode, wantStatus = specconst.DependencyDown, http.StatusServiceUnavailable
			}
			if rec.Code != wantStatus || env.Code != wantCode {
				t.Fatalf("失败关闭不合规: status=%d env=%+v", rec.Code, env)
			}
			if rec.Header().Get(specconst.HeaderRequestID) == "" ||
				rec.Header().Get(specconst.HeaderCache) != specconst.CacheNoStore ||
				rec.Header().Get(specconst.HeaderTrace) == "" {
				t.Fatal("缺请求号、no-store 或追踪头")
			}
		})
	}
}

// TestNilUseCases 复核缺应用用例或规则表时不允许启动空壳。
func TestNilUseCases(t *testing.T) {
	if _, err := NewMux(Options{}); err == nil {
		t.Fatal("空用例不应装配成功")
	}
}

// TestReadiness 表驱动复核分面就绪与 Engine 证据端不可用时已接纳读链不被摘除。
func TestReadiness(t *testing.T) {
	cases := []struct {
		name      string
		kinds     map[application.PortKind]bool
		wantReady bool
	}{
		{"全部可用", allFacets(true), true},
		{"Engine 证据端不可用", map[application.PortKind]bool{
			application.PortDatabase: true, application.PortIdentity: true,
			application.PortTaskVisibility: true,
		}, true},
		{"数据库不可用", map[application.PortKind]bool{
			application.PortIdentity: true, application.PortTaskVisibility: true,
		}, false},
		{"可见性权威不可用", map[application.PortKind]bool{
			application.PortDatabase: true, application.PortIdentity: true,
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useCases, err := application.NewUseCases(infrastructure.SystemClock{}, testDeps(tc.kinds))
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			ready, facets := Readiness(useCases)
			if ready != tc.wantReady {
				t.Fatalf("就绪 %v，期望 %v", ready, tc.wantReady)
			}
			if !tc.wantReady && facets[application.PortEngineProof] {
				t.Fatal("Engine 证据端不应改变失败关闭结果")
			}
			handler, err := NewMux(Options{UseCases: useCases, Authz: testAuthz(t)})
			if err != nil {
				t.Fatalf("构造失败: %v", err)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, readyPath, nil))
			wantStatus := http.StatusOK
			if !tc.wantReady {
				wantStatus = http.StatusServiceUnavailable
			}
			if rec.Code != wantStatus {
				t.Fatalf("探针状态 %d，期望 %d", rec.Code, wantStatus)
			}
		})
	}
}
