package authorityclient

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// testServer 构造隔离 TLS 权威端，CA 固定为服务证书，不接触正式凭据。
func testServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, string) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	ca := string(pem.EncodeToMemory(&pem.Block{
		Type: "CERTIFICATE", Bytes: server.Certificate().Raw,
	}))
	return server, ca
}

// clientOf 用短超时构造专用客户端，避免测试依赖线上阈值。
func clientOf(t *testing.T, baseURL, ca string) *Client {
	t.Helper()
	client, err := New(Config{
		BaseURL: baseURL, CAPEM: ca,
		Timeout: 20 * time.Millisecond, HandshakeTimeout: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("构造客户端失败: %v", err)
	}
	return client
}

// codeOf 从带码异常提取六位码，测试不解析文案。
func codeOf(t *testing.T, err error) int {
	t.Helper()
	fault, ok := err.(*specconst.Fault)
	if !ok {
		t.Fatalf("异常未带错误码: %v", err)
	}
	return fault.Code()
}

// TestCallClassification 表驱动复核 3xx、坏响应、超时与依赖故障的选码。
func TestCallClassification(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		want    int
	}{
		{"正常响应", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}, 0},
		{"3xx 不重定向", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "https://other.invalid")
			w.WriteHeader(http.StatusFound)
		}, specconst.BadUpstream},
		{"坏响应", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}, specconst.BadUpstream},
		{"响应头超时", func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(80 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		}, specconst.UpstreamTimeout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, ca := testServer(t, tc.handler)
			err := clientOf(t, server.URL, ca).Call(context.Background(), "/verify")
			if tc.want == 0 {
				if err != nil {
					t.Fatalf("正常响应不应报错: %v", err)
				}
				return
			}
			if codeOf(t, err) != tc.want {
				t.Fatalf("错误码 %d，期望 %d", codeOf(t, err), tc.want)
			}
		})
	}
	t.Run("依赖不可用", func(t *testing.T) {
		server, ca := testServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		client := clientOf(t, server.URL, ca)
		server.Close()
		if got := codeOf(t, client.Call(context.Background(), "/verify")); got != specconst.DependencyDown {
			t.Fatalf("错误码 %d，期望 %d", got, specconst.DependencyDown)
		}
	})
	t.Run("无请求内回环", func(t *testing.T) {
		server, ca := testServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		client := clientOf(t, server.URL, ca)
		ctx := NewOutboundContext(context.Background())
		if got := codeOf(t, client.Call(ctx, "/verify")); got != specconst.DependencyDown {
			t.Fatalf("嵌套远端核验未被拒绝: %d", got)
		}
	})
}

// TestNewConfig 表驱动复核固定 CA、HTTPS 基址与超时的启动校验。
func TestNewConfig(t *testing.T) {
	server, ca := testServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"缺 CA", func(c *Config) { c.CAPEM = "" }},
		{"坏 CA", func(c *Config) { c.CAPEM = "not-a-pem" }},
		{"明文基址", func(c *Config) { c.BaseURL = "http://identity.isolated" }},
		{"缺超时", func(c *Config) { c.Timeout = 0 }},
		{"缺握手超时", func(c *Config) { c.HandshakeTimeout = 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{
				BaseURL: server.URL, CAPEM: ca,
				Timeout: 20 * time.Millisecond, HandshakeTimeout: 20 * time.Millisecond,
			}
			tc.mutate(&cfg)
			if _, err := New(cfg); err == nil {
				t.Fatal("非法配置不应构造客户端")
			}
		})
	}
}

// TestDiagnosticLog 复核日志字段固定且不含票据 URL、正文、token 或密钥。
func TestDiagnosticLog(t *testing.T) {
	var buf bytes.Buffer
	record := Diagnostic{
		RequestID: "req_isolated_0001", TraceID: "trace_1", SpanID: "span_1",
		Status: "denied", Code: specconst.DependencyDown, ElapsedMs: 12,
	}
	if err := LogStep(&buf, record); err != nil {
		t.Fatalf("写诊断日志失败: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(buf.Bytes(), &fields); err != nil {
		t.Fatalf("解析日志失败: %v", err)
	}
	if len(fields) != 6 {
		t.Fatalf("日志字段数 %d，期望 6", len(fields))
	}
	for _, token := range []string{"url", "token", "body", "secret", "key", "ticket"} {
		if _, ok := fields[token]; ok {
			t.Fatalf("日志含敏感字段 %s", token)
		}
	}
	if strings.Contains(strings.ToLower(buf.String()), "artifact-access") {
		t.Fatal("日志不应含访问 URL")
	}
}
