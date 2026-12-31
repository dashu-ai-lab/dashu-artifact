// Package engineproofhttp 装配 Engine 只读原意图与终态证据端分面。
package engineproofhttp

import (
	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure"
)

// New 按证据端基址是否配置返回分面；不可用时只关闭依赖其的分面，不摘除已接纳读。
func New(baseURL string) infrastructure.Adapter {
	return infrastructure.NewAdapter(application.PortEngineProof, baseURL != "")
}
