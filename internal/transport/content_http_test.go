// 13／14 内容入口 HTTP 形状的表驱动正反例；桩端口只回零字节，不触达对象或密文。
package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

type stubRouteContentPort struct {
	grant      application.ContentGrant
	authorizeE error
	recheckE   error
	authorizes int
}

func (p *stubRouteContentPort) Authorize(context.Context,
	application.ContentAccessRequest) (application.ContentGrant, error) {
	p.authorizes++
	return p.grant, p.authorizeE
}

func (p *stubRouteContentPort) Recheck(context.Context,
	application.ContentAccessRequest, int64) error {
	return p.recheckE
}

type stubRouteContentBytes struct{ calls int }

func (p *stubRouteContentBytes) Read(_ context.Context, _ string, _ string,
	_ int64, length int64) ([]byte, error) {
	p.calls++
	return make([]byte, length), nil
}

type contentFixture struct {
	access *stubRouteContentPort
	bytes  *stubRouteContentBytes
}

func contentTestFixture() (*contentFixture, application.ContentBinding) {
	digest := domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength)
	binding := application.ContentBinding{VersionID: "v_1", Digest: digest,
		SessionRef: "session_1"}
	return &contentFixture{bytes: &stubRouteContentBytes{}, access: &stubRouteContentPort{
		grant: application.ContentGrant{VersionID: "v_1", Digest: digest,
			Action: domain.TicketActionRead, ETag: `"v_1"`, SizeBytes: 1024,
			MediaType: "application/octet-stream", AttachmentName: "file.bin",
			ExpiresAt: 100, Now: 10, PlatformSession: true, DeviceProof: true,
			SourceAllowed: true, RecheckBytes: 256, RecheckMillis: 2}}}, binding
}

func contentHandler(t *testing.T, f *contentFixture,
	binding application.ContentBinding) http.Handler {
	t.Helper()
	useCases, err := application.NewContentAccessUseCases(f.access)
	if err != nil {
		t.Fatalf("装配内容用例失败: %v", err)
	}
	return catalogHandler(t, CatalogOptions{Content: useCases, ContentBytes: f.bytes,
		ContentBinding: binding, DeviceRef: "placeholder-device"})
}

type contentRouteCase struct {
	name       string
	method     string
	path       string
	headers    map[string]string
	mutate     func(*contentFixture)
	wantStatus int
	wantCode   int
	wantBody   int
	wantHeader map[string]string
}

// contentShapeCases 是全文／HEAD／单 Range 与内容头的正反例。
func contentShapeCases() []contentRouteCase {
	return []contentRouteCase{
		{"全文 200", http.MethodGet, pathAccess + "ticket_1/content", nil,
			func(*contentFixture) {}, http.StatusOK, 0, 1024,
			map[string]string{headerETag: `"v_1"`, headerContentLength: "1024",
				specconst.HeaderContentType: "application/octet-stream",
				specconst.HeaderCache:       specconst.CacheNoStore}},
		{"HEAD 不跳过验权且无正文", http.MethodHead, pathAccess + "ticket_1/content", nil,
			func(*contentFixture) {}, http.StatusOK, 0, 0,
			map[string]string{headerETag: `"v_1"`, headerContentLength: "1024"}},
		{"单范围 206 与 Content-Range", http.MethodGet, pathAccess + "ticket_1/content",
			map[string]string{"Range": "bytes=0-9"},
			func(*contentFixture) {}, http.StatusPartialContent, 0, 10,
			map[string]string{headerContentRange: "bytes 0-9/1024",
				headerContentLength: "10"}},
	}
}

// contentExceptionCases 是协议例外、失败关闭与 405 的正反例。
func contentExceptionCases() []contentRouteCase {
	return []contentRouteCase{
		{"多段 Range 不泄露大小", http.MethodGet, pathAccess + "ticket_1/content",
			map[string]string{"Range": "bytes=0-9,20-29"},
			func(*contentFixture) {}, http.StatusBadRequest, specconst.Invalid, 0, nil},
		{"条件头待联签", http.MethodGet, pathAccess + "ticket_1/content",
			map[string]string{conditionalIfMatch: `"v_1"`},
			func(*contentFixture) {}, http.StatusBadRequest, specconst.Invalid, 0, nil},
		{"当前权限已撤不发正文", http.MethodGet, pathAccess + "ticket_1/content", nil,
			func(f *contentFixture) { f.access.grant.SourceAllowed = false },
			http.StatusForbidden, specconst.Forbidden, 0, nil},
		{"复查预算未冻结", http.MethodGet, pathAccess + "ticket_1/content", nil,
			func(f *contentFixture) {
				f.access.grant.RecheckBytes = domain.StreamRecheckBudgetUnset
			}, http.StatusServiceUnavailable, specconst.DependencyDown, 0, nil},
		{"非法路径失败关闭", http.MethodGet, pathAccess + "ticket_1/x/content", nil,
			func(*contentFixture) {}, http.StatusNotFound, specconst.NotFound, 0, nil},
		{"方法不符 405 无正文", http.MethodPost, pathAccess + "ticket_1/content", nil,
			func(*contentFixture) {}, http.StatusMethodNotAllowed, 0, 0, nil},
	}
}

// TestContentRoutes 复核逐次验权、内容头、协议例外与追踪／缓存头。
func TestContentRoutes(t *testing.T) {
	cases := append(contentShapeCases(), contentExceptionCases()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, binding := contentTestFixture()
			tc.mutate(f)
			handler := contentHandler(t, f, binding)
			req := httptest.NewRequest(tc.method, tc.path, nil)
			for key, value := range tc.headers {
				req.Header.Set(key, value)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("状态 %d，期望 %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusMethodNotAllowed {
				if rec.Body.Len() != 0 ||
					rec.Header().Get(specconst.HeaderAllow) != allowGetHead {
					t.Fatal("405 例外不合规")
				}
				return
			}
			if rec.Header().Get(specconst.HeaderRequestID) == "" ||
				rec.Header().Get(specconst.HeaderTrace) == "" {
				t.Fatal("缺请求号或追踪头")
			}
			if tc.wantCode != 0 {
				var env platform.Envelope
				if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
					t.Fatalf("验权前错误应为三字段信封: %v", err)
				}
				if env.Code != tc.wantCode || env.Data != nil {
					t.Fatalf("失败信封不合规: %+v", env)
				}
				return
			}
			if rec.Body.Len() != tc.wantBody {
				t.Fatalf("正文长度 %d，期望 %d", rec.Body.Len(), tc.wantBody)
			}
			for key, value := range tc.wantHeader {
				if rec.Header().Get(key) != value {
					t.Fatalf("响应头 %s=%s，期望 %s", key, rec.Header().Get(key), value)
				}
			}
			if f.access.authorizes != 1 {
				t.Fatalf("逐次验权 %d 次，期望 1 次", f.access.authorizes)
			}
		})
	}
}

// TestContentStreamFaultLogIsDesensitized 复核停发日志不含 URL／票据／正文／凭据。
func TestContentStreamFaultLogIsDesensitized(t *testing.T) {
	f, binding := contentTestFixture()
	f.access.recheckE = specconst.New(specconst.Forbidden)
	handler := contentHandler(t, f, binding)
	var buffer bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&buffer)
	defer log.SetOutput(previous)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		pathAccess+"ticket_1/content", nil))
	text := buffer.String()
	if !strings.Contains(text, "code=403001") || !strings.Contains(text, "delivered=0") {
		t.Fatalf("停发日志须含登记码与已交付量: %s", text)
	}
	for _, secret := range []string{"ticket_1", "session_1", "placeholder-device", "v_1"} {
		if strings.Contains(text, secret) {
			t.Fatalf("日志泄露关联凭据或票据: %s", text)
		}
	}
}
