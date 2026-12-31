// Package authorityclient 实现外部权威的专用 HTTPS 窄客户端与结构化诊断日志。
// 远端核验只在事务外进行；不产生请求内回环，不打印票据 URL、正文、token 或密钥。
package authorityclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// 固定最低 TLS 版本；两类超时由配置注入，不设线上默认候选值。
const minimumTLSVersion = tls.VersionTLS13

// Config 是外部权威客户端的固定配置，全部来自独立前缀的启动配置。
type Config struct {
	BaseURL          string
	CAPEM            string
	LeafCertPEM      string
	LeafKeyPEM       string
	Timeout          time.Duration
	HandshakeTimeout time.Duration
}

// Client 是单个权威分面的专用客户端，不共享通用代理或重定向链。
type Client struct {
	baseURL string
	http    *http.Client
}

type outboundKey struct{}

// NewOutboundContext 标记一次锁外远端核验；嵌套调用视为请求内回环并拒绝。
func NewOutboundContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, outboundKey{}, true)
}

// New 构造固定 CA／叶证书、TLS 1.3、有界超时且禁重定向的专用客户端。
func New(cfg Config) (*Client, error) {
	parsed, err := url.Parse(cfg.BaseURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil, specconst.New(specconst.Internal)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(cfg.CAPEM)) {
		return nil, specconst.New(specconst.Internal)
	}
	tlsConfig := &tls.Config{RootCAs: pool, MinVersion: minimumTLSVersion}
	if cfg.LeafCertPEM != "" && cfg.LeafKeyPEM != "" {
		pair, err := tls.X509KeyPair([]byte(cfg.LeafCertPEM), []byte(cfg.LeafKeyPEM))
		if err != nil {
			return nil, specconst.New(specconst.Internal)
		}
		tlsConfig.Certificates = []tls.Certificate{pair}
	}
	if cfg.Timeout <= 0 || cfg.HandshakeTimeout <= 0 {
		return nil, specconst.New(specconst.Internal)
	}
	transport := &http.Transport{
		TLSClientConfig:       tlsConfig,
		TLSHandshakeTimeout:   cfg.HandshakeTimeout,
		ResponseHeaderTimeout: cfg.Timeout,
		DisableKeepAlives:     true,
	}
	return &Client{
		baseURL: cfg.BaseURL,
		http: &http.Client{
			Transport: transport, Timeout: cfg.Timeout + cfg.HandshakeTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// Call 锁外核验一次权威；只按实际责任域把结果收敛到已登记错误码。
func (c *Client) Call(ctx context.Context, path string) error {
	if c == nil || c.http == nil {
		return specconst.New(specconst.Internal)
	}
	if ctx.Value(outboundKey{}) != nil {
		return specconst.New(specconst.DependencyDown)
	}
	target, err := url.JoinPath(c.baseURL, path)
	if err != nil {
		return specconst.Wrap(specconst.BadUpstream, err)
	}
	req, err := http.NewRequestWithContext(NewOutboundContext(ctx), http.MethodGet, target, nil)
	if err != nil {
		return specconst.Wrap(specconst.BadUpstream, err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return classifyTransportError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusMultipleChoices || resp.StatusCode < http.StatusOK {
		return specconst.New(specconst.BadUpstream)
	}
	return nil
}

// classifyTransportError 区分超时、依赖不可用与上游坏响应，不机械透传原文。
func classifyTransportError(err error) error {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return specconst.Wrap(specconst.UpstreamTimeout, err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return specconst.Wrap(specconst.UpstreamTimeout, err)
	}
	return specconst.Wrap(specconst.DependencyDown, err)
}
