package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// testCertificatePEM 在内存生成隔离测试证书，不写工作区外临时文件、不接触正式凭据。
func testCertificatePEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("生成测试密钥失败: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "artifact-isolated-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IsCA:         true,
		KeyUsage:     x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("生成测试证书失败: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// testConfig 构造 14 项占位动作与合法证书；所有值仅供隔离测试。
func testConfig(t *testing.T) Config {
	t.Helper()
	actions := make([]string, 0, domain.CatalogOperationCount)
	for _, operation := range domain.CatalogOperations {
		actions = append(actions, "placeholder-action-"+operation)
	}
	return Config{
		ListenAddress:      "127.0.0.1:0",
		Audience:           "placeholder-audience",
		ActionWhitelist:    actions,
		AllowedCallers:     []string{"placeholder-caller"},
		DSN:                "postgres://isolated/artifact",
		LeafCertPEM:        testCertificatePEM(t),
		CAPEM:              testCertificatePEM(t),
		IdentityURL:        "https://identity.isolated",
		TaskEligibilityURL: "https://task-eligibility.isolated",
		TaskVisibilityURL:  "https://task-visibility.isolated",
		EngineProofURL:     "https://engine-proof.isolated",
		OutboundTimeout:    2 * time.Second,
	}
}

// TestConfigValidation 表驱动复核缺配置、坏证书、演示凭据与非法基址的拒绝启动。
func TestConfigValidation(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*Config)
		wantErr bool
	}{
		{"完整配置", func(*Config) {}, false},
		{"缺受众", func(c *Config) { c.Audience = "" }, true},
		{"空白名单", func(c *Config) { c.ActionWhitelist = nil }, true},
		{"动作重复", func(c *Config) { c.ActionWhitelist[1] = c.ActionWhitelist[0] }, true},
		{"缺允许调用方", func(c *Config) { c.AllowedCallers = nil }, true},
		{"缺 DSN", func(c *Config) { c.DSN = "" }, true},
		{"错证书", func(c *Config) { c.LeafCertPEM = "not-a-pem" }, true},
		{"演示凭据回退", func(c *Config) { c.Audience = "demo-token-audience" }, true},
		{"示例地址回退", func(c *Config) { c.IdentityURL = "https://example.com" }, true},
		{"非 HTTPS 基址", func(c *Config) { c.EngineProofURL = "http://engine.isolated" }, true},
		{"缺超时", func(c *Config) { c.OutboundTimeout = 0 }, true},
		{"缺监听地址", func(c *Config) { c.ListenAddress = "" }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig(t)
			tc.mutate(&cfg)
			if err := cfg.Validate(); (err != nil) != tc.wantErr {
				t.Fatalf("校验结果 %v，期望失败=%v", err, tc.wantErr)
			}
		})
	}
	t.Run("候选开关默认关闭", func(t *testing.T) {
		cfg := testConfig(t)
		if cfg.Candidates != (CandidateSwitches{}) || cfg.EnabledCandidates() != 0 {
			t.Fatal("候选开关不应默认开启")
		}
	})
}

// TestRunCheck 复核两种检查模式复用正式装配且不监听、不迁移、不调用工具。
func TestRunCheck(t *testing.T) {
	cfg := testConfig(t)
	cases := []struct {
		name    string
		flag    string
		mutate  func(*Config)
		wantErr bool
	}{
		{"check-config", checkConfigFlag, func(*Config) {}, false},
		{"check-assembly", checkAssemblyFlag, func(*Config) {}, false},
		{"check-config 缺受众", checkConfigFlag, func(c *Config) { c.Audience = "" }, true},
		{"check-assembly 空白名单", checkAssemblyFlag, func(c *Config) { c.ActionWhitelist = nil }, true},
		{"未知模式", "--check-unknown", func(*Config) {}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			current := cfg
			tc.mutate(&current)
			if err := runCheck(tc.flag, current); (err != nil) != tc.wantErr {
				t.Fatalf("检查结果 %v，期望失败=%v", err, tc.wantErr)
			}
		})
	}
}

// TestProbeBounds 复核探针越权与非目录路径失败关闭，探针不承载业务数据。
func TestProbeBounds(t *testing.T) {
	handler, err := assemble(testConfig(t))
	if err != nil {
		t.Fatalf("装配失败: %v", err)
	}
	cases := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantCode   int
	}{
		{"healthz", http.MethodGet, "/healthz", 200, 0},
		{"readyz", http.MethodGet, "/readyz", 200, 0},
		{"探针方法不支持", http.MethodPost, "/healthz", 405, 0},
		{"目录已注册但未注入用例", http.MethodGet, "/internal/v1/tasks/t_1/artifacts", 503,
			specconst.DependencyDown},
		{"内容目录未注入用例", http.MethodGet, "/api/v1/artifact-access/t_1/content", 503,
			specconst.DependencyDown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != tc.wantStatus {
				t.Fatalf("状态 %d，期望 %d", rec.Code, tc.wantStatus)
			}
			if tc.wantCode != 0 {
				if rec.Header().Get("Content-Type") != specconst.JSONMediaType {
					t.Fatal("失败响应应为三字段信封")
				}
			} else if rec.Body.Len() != 0 {
				t.Fatal("探针不应承载业务数据或正文")
			}
			if rec.Header().Get(specconst.HeaderRequestID) == "" ||
				rec.Header().Get(specconst.HeaderCache) != specconst.CacheNoStore {
				t.Fatal("缺请求号或 no-store")
			}
		})
	}
}
