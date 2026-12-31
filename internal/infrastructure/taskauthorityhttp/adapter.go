// Package taskauthorityhttp 装配任务中心资格端与可见性只读端两个分面。
package taskauthorityhttp

import (
	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure"
)

// NewEligibility 装配资格／阶段核验分面；未配置即不推进写入。
func NewEligibility(baseURL string) infrastructure.Adapter {
	return infrastructure.NewAdapter(application.PortTaskEligibility, baseURL != "")
}

// NewVisibility 装配已接纳确切 Ref 的可见性只读分面；未配置即读侧失败关闭。
func NewVisibility(baseURL string) infrastructure.Adapter {
	return infrastructure.NewAdapter(application.PortTaskVisibility, baseURL != "")
}
