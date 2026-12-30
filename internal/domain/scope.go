// Package domain 保存成果域不变量：可信作用域、坐标、状态轴与摘要格式，不依赖网络或数据库。
package domain

// Scope 由可信服务上下文给出，不由报文自报身份、设备或租户头填充。
type Scope struct {
	TenantID       string
	EnvironmentRef string
}

// Valid 检查作用域完整性；未知作用域不进入写入、查证或读侧判定。
func (s Scope) Valid() bool {
	return s.TenantID != "" && s.EnvironmentRef != ""
}
