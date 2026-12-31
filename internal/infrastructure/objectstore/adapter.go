// Package objectstore 装配受管对象/私有密文承载分面，SDK 与桶策略不在此选定。
package objectstore

import (
	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure"
)

// New 按对象端是否配置返回对象分面；未配置即候选分支失败关闭。
func New(endpoint string) infrastructure.Adapter {
	return infrastructure.NewAdapter(application.PortObjectStore, endpoint != "")
}
