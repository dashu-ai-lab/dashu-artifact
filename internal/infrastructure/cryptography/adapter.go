// Package cryptography 装配 KMS 包封引用分面，包封字节不入库、不落明文密钥。
package cryptography

import (
	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure"
)

// New 按 KMS 引用是否配置返回密钥分面；密钥不可用即失败关闭、不降级明文。
func New(kmsRef string) infrastructure.Adapter {
	return infrastructure.NewAdapter(application.PortKeyManagement, kmsRef != "")
}
