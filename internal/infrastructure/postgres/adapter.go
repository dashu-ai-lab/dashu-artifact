// Package postgres 装配成果库单库事务分面，运行时 SQL 由后续持久层任务注入。
package postgres

import (
	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure"
)

// New 按 DSN 是否配置返回数据库分面；未配置不建立连接，也不放行写入。
func New(dsn string) infrastructure.Adapter {
	return infrastructure.NewAdapter(application.PortDatabase, dsn != "")
}
