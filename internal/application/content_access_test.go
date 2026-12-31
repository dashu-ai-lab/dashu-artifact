// ACA-01–ACA-04 的表驱动正反例；桩端口不持有正文、URL 或私有对象键。
package application

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

type stubContentAccessPort struct {
	grant      ContentGrant
	authorizeE error
	recheckE   error
	revokeAt   int64
	authorizes int
	rechecks   int
}

func (p *stubContentAccessPort) Authorize(context.Context,
	ContentAccessRequest) (ContentGrant, error) {
	p.authorizes++
	return p.grant, p.authorizeE
}

func (p *stubContentAccessPort) Recheck(context.Context, ContentAccessRequest,
	int64) error {
	p.rechecks++
	if p.recheckE != nil {
		return p.recheckE
	}
	if p.revokeAt >= 0 && int64(p.rechecks) > p.revokeAt {
		return specconst.New(specconst.Forbidden)
	}
	return p.recheckE
}

func contentRequest() ContentAccessRequest {
	return ContentAccessRequest{Scope: visibilityScope(), TicketID: "ticket_1",
		SessionRef: "session_1", DeviceRef: "device_1", VersionID: "v_1",
		Digest: domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength),
		Method: "GET"}
}

func contentPort() *stubContentAccessPort {
	return &stubContentAccessPort{revokeAt: -1, grant: ContentGrant{
		VersionID: "v_1", Action: domain.TicketActionRead, ETag: `"v_1"`,
		Digest:    domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength),
		SizeBytes: 1024, MediaType: "application/octet-stream", AttachmentName: "file.bin",
		ExpiresAt: 100, Now: 10, PlatformSession: true, DeviceProof: true,
		SourceAllowed: true, RecheckBytes: 256, RecheckMillis: 2}}
}

type contentCase struct {
	name       string
	mutate     func(*stubContentAccessPort, *ContentAccessRequest)
	code       int
	wantStatus int
	wantLength int64
	wantRange  string
	wantHead   bool
}

// contentShapeCases 是全文／HEAD／单 Range 与协议例外的正反例。
func contentShapeCases() []contentCase {
	return []contentCase{
		{"全文 200", func(*stubContentAccessPort, *ContentAccessRequest) {}, 0,
			ContentStatusFull, 1024, "", false},
		{"HEAD 不跳过验权", func(_ *stubContentAccessPort, r *ContentAccessRequest) {
			r.Method = "HEAD"
		}, 0, ContentStatusFull, 1024, "", true},
		{"合法单范围 206", func(_ *stubContentAccessPort, r *ContentAccessRequest) {
			r.RangeHeader = "bytes=0-9"
		}, 0, ContentStatusPartial, 10, "bytes 0-9/1024", false},
		{"多段范围被拒", func(_ *stubContentAccessPort, r *ContentAccessRequest) {
			r.RangeHeader = "bytes=0-9,20-29"
		}, specconst.Invalid, 0, 0, "", false},
		{"越界范围不泄露大小", func(_ *stubContentAccessPort, r *ContentAccessRequest) {
			r.RangeHeader = "bytes=1000-2000"
		}, specconst.Invalid, 0, 0, "", false},
		{"后缀范围被拒", func(_ *stubContentAccessPort, r *ContentAccessRequest) {
			r.RangeHeader = "bytes=-10"
		}, specconst.Invalid, 0, 0, "", false},
		{"HEAD-Range 交互待冻结", func(_ *stubContentAccessPort, r *ContentAccessRequest) {
			r.Method, r.RangeHeader = "HEAD", "bytes=0-9"
		}, specconst.Invalid, 0, 0, "", false},
		{"条件头待冻结", func(_ *stubContentAccessPort, r *ContentAccessRequest) {
			r.Conditional = true
		}, specconst.Invalid, 0, 0, "", false},
	}
}

// contentAuthorityCases 是逐次验权、动作绑定与复查预算的正反例。
func contentAuthorityCases() []contentCase {
	return []contentCase{
		{"当前权限已撤不发正文", func(p *stubContentAccessPort, _ *ContentAccessRequest) {
			p.grant.SourceAllowed = false
		}, specconst.Forbidden, 0, 0, "", false},
		{"设备证明不匹配", func(p *stubContentAccessPort, _ *ContentAccessRequest) {
			p.grant.DeviceProof = false
		}, specconst.Forbidden, 0, 0, "", false},
		{"票据绝对截止已过", func(p *stubContentAccessPort, _ *ContentAccessRequest) {
			p.grant.ExpiresAt = p.grant.Now
		}, specconst.Forbidden, 0, 0, "", false},
		{"版本错配不追认", func(p *stubContentAccessPort, _ *ContentAccessRequest) {
			p.grant.VersionID = "v_2"
		}, specconst.Forbidden, 0, 0, "", false},
		{"票据动作错配", func(p *stubContentAccessPort, _ *ContentAccessRequest) {
			p.grant.Action = "OTHER"
		}, specconst.Forbidden, 0, 0, "", false},
		{"复查预算未冻结失败关闭", func(p *stubContentAccessPort, _ *ContentAccessRequest) {
			p.grant.RecheckBytes = domain.StreamRecheckBudgetUnset
		}, specconst.DependencyDown, 0, 0, "", false},
		{"安全媒体类型名单外", func(p *stubContentAccessPort, _ *ContentAccessRequest) {
			p.grant.MediaType = "text/html"
		}, specconst.DependencyDown, 0, 0, "", false},
		{"附件名路径遍历", func(p *stubContentAccessPort, _ *ContentAccessRequest) {
			p.grant.AttachmentName = "../secret.bin"
		}, specconst.DependencyDown, 0, 0, "", false},
		{"缺平台会话", func(_ *stubContentAccessPort, r *ContentAccessRequest) {
			r.SessionRef = ""
		}, specconst.Unauthorized, 0, 0, "", false},
		{"权威 503002", func(p *stubContentAccessPort, _ *ContentAccessRequest) {
			p.authorizeE = specconst.New(specconst.PolicyDown)
		}, specconst.PolicyDown, 0, 0, "", false},
		{"权威 504001", func(p *stubContentAccessPort, _ *ContentAccessRequest) {
			p.authorizeE = specconst.New(specconst.UpstreamTimeout)
		}, specconst.UpstreamTimeout, 0, 0, "", false},
	}
}

// TestContentOpen 复核逐次验权、响应形状与不泄露对象大小。
func TestContentOpen(t *testing.T) {
	cases := append(contentShapeCases(), contentAuthorityCases()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := contentPort()
			req := contentRequest()
			tc.mutate(port, &req)
			useCases, err := NewContentAccessUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			plan, err := useCases.Open(context.Background(), req)
			wantAuthorizes := 1
			if tc.code == specconst.Unauthorized {
				wantAuthorizes = 0
			}
			if faultCode(err) != tc.code || port.authorizes != wantAuthorizes {
				t.Fatalf("期望错误码 %d／逐次验权 %d 次，实际 %v／%d 次", tc.code,
					wantAuthorizes, err, port.authorizes)
			}
			if tc.code != 0 {
				return
			}
			if plan.Status != tc.wantStatus || plan.ContentLength != tc.wantLength ||
				plan.ContentRange != tc.wantRange || plan.Head != tc.wantHead ||
				plan.ETag != `"v_1"` || plan.RecheckBytes <= 0 {
				t.Fatalf("内容响应计划不合规: %+v", plan)
			}
		})
	}
}

// TestContentStreamRecheck 复核流内撤权在复查边界停发并如实记录已交付量。
func TestContentStreamRecheck(t *testing.T) {
	cases := []struct {
		name          string
		revokeAt      int64
		code          int
		wantDelivered int64
		wantStopped   bool
		wantRechecks  int
	}{
		{"全文按预算复查", -1, 0, 1024, false, 4},
		{"首次边界后撤权", 1, specconst.Forbidden, 256, true, 2},
		{"复查权威不可用", 0, specconst.DependencyDown, 0, true, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := contentPort()
			port.revokeAt = tc.revokeAt
			if tc.revokeAt == 0 {
				port.recheckE = specconst.New(specconst.DependencyDown)
			}
			useCases, err := NewContentAccessUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			plan, err := useCases.Open(context.Background(), contentRequest())
			if err != nil {
				t.Fatalf("开局失败: %v", err)
			}
			record, err := useCases.Stream(context.Background(), contentRequest(), plan,
				func(int64, int64) error { return nil })
			if faultCode(err) != tc.code || record.DeliveredBytes != tc.wantDelivered ||
				record.StoppedByRevocation != tc.wantStopped || port.rechecks != tc.wantRechecks {
				t.Fatalf("流内复查不合规: err=%v record=%+v rechecks=%d", err,
					record, port.rechecks)
			}
			if record.MaxDetectionInterval != plan.RecheckMillis {
				t.Fatal("最大检测间隔须如实记录，不宣称零时延撤权")
			}
		})
	}
}

// TestNoPresignedOrRedirect 静态断言内容路径不签发直链、重定向或路径推断。
func TestNoPresignedOrRedirect(t *testing.T) {
	for _, path := range []string{"content_access.go", "../transport/content_http.go"} {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读取源码失败: %v", err)
		}
		code := transactionCode(text)
		for name, pattern := range map[string]*regexp.Regexp{
			"预签名直链":   regexp.MustCompile(`(?i)presign|PreSignedURL`),
			"URI 重定向": regexp.MustCompile(`(?i)http\.Redirect|HeaderLocation`),
			"对象定位":    regexp.MustCompile(`(?i)object_key|bucket`),
		} {
			if pattern.MatchString(code) {
				t.Fatalf("%s 出现 %s", path, name)
			}
		}
	}
}
