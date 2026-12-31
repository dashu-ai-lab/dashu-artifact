// Package identityhttp 装配 Identity 权威客户端分面，专用 HTTPS 适配由后续任务实现。
package identityhttp

import (
	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure"
)

// New 按权威基址是否配置返回身份分面；未配置即逐动作授权失败关闭。
func New(baseURL string) infrastructure.Adapter {
	return infrastructure.NewAdapter(application.PortIdentity, baseURL != "")
}
