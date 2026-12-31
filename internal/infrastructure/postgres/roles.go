// 启动角色门禁：只读核对当前角色的越权标记与对象所有权，不重授角色、不执行 DDL。
// 越权按 503002 口径拒绝启动，目录查询不可用按 503001 口径失败关闭。
package postgres

import (
	"context"
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

var errRolePrivileged = errors.New("运行角色持有 DDL、整表 UPDATE、BYPASSRLS 或对象所有权")

const (
	roleSchemaArtifact = "artifact"

	sqlCurrentRoleFlags = `SELECT rolsuper, rolcreatedb, rolcreaterole, rolbypassrls
 FROM pg_catalog.pg_roles WHERE rolname = current_user`

	sqlOwnedArtifactObjects = `SELECT count(*) FROM pg_catalog.pg_class c
 JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
 WHERE n.nspname = $1
 AND c.relowner = (SELECT oid FROM pg_catalog.pg_roles WHERE rolname = current_user)`

	sqlTableUpdateGrants = `SELECT count(*) FROM information_schema.role_table_grants
 WHERE grantee = current_user AND table_schema = $1 AND privilege_type = 'UPDATE'`
)

// RoleGate 只保存目标 Schema，独立连接池由组合根注入，宿主不持迁移角色。
type RoleGate struct {
	schema string
}

// NewRoleGate 按目标 Schema 构造门禁；非成果单 Schema 一律拒绝。
func NewRoleGate(schema string) (RoleGate, error) {
	if schema != roleSchemaArtifact {
		return RoleGate{}, specconst.Wrap(specconst.PolicyDown, errContentIncomplete)
	}
	return RoleGate{schema: schema}, nil
}

// Check 复核无超管／建库建角色／BYPASSRLS、无对象所有权、无整表 UPDATE 授权。
func (g RoleGate) Check(ctx context.Context, ex Executor) error {
	if g.schema != roleSchemaArtifact {
		return specconst.Wrap(specconst.PolicyDown, errContentIncomplete)
	}
	var super, createDB, createRole, bypassRLS bool
	err := ex.QueryRow(ctx, sqlCurrentRoleFlags).Scan(&super, &createDB, &createRole, &bypassRLS)
	if err != nil {
		return specconst.Wrap(specconst.DatabaseDown, err)
	}
	if super || createDB || createRole || bypassRLS {
		return specconst.Wrap(specconst.PolicyDown, errRolePrivileged)
	}
	for _, statement := range []string{sqlOwnedArtifactObjects, sqlTableUpdateGrants} {
		var count int
		if err = ex.QueryRow(ctx, statement, g.schema).Scan(&count); err != nil {
			return specconst.Wrap(specconst.DatabaseDown, err)
		}
		if count != 0 {
			return specconst.Wrap(specconst.PolicyDown, errRolePrivileged)
		}
	}
	return nil
}
