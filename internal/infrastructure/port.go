package infrastructure

import "github.com/dashu-ai-lab/dashu-artifact/internal/application"

// Adapter 是外部依赖的通用装配壳：只保存分面与是否就绪，不承载第三方 SDK 对象。
type Adapter struct {
	kind      application.PortKind
	available bool
}

// NewAdapter 按分面与配置状态构造；未配置时 available 为 false，即失败关闭。
func NewAdapter(kind application.PortKind, configured bool) Adapter {
	return Adapter{kind: kind, available: configured}
}

// Kind 返回窄端口分面，供组合根校验是否错配。
func (a Adapter) Kind() application.PortKind {
	return a.kind
}

// Available 说明该分面是否已具备可用配置，未配置不得放行写入或核验。
func (a Adapter) Available() bool {
	return a.available
}
