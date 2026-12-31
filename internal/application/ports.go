// Package application 划定用例与事务边界，只依赖领域与窄端口，不访问 SQL 或文件路径。
package application

import (
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
)

// Clock 是主库时钟的窄端口，供锁内复核使用；不引入具体基础设施类型。
type Clock interface {
	NowUnixMilli() int64
}

// PortKind 标识窄端口分面，装配自检只比较分面名，不接触第三方 SDK 类型。
type PortKind string

// 七个注入分面：数据库、对象、KMS 与四个外部权威客户端。
const (
	PortDatabase        PortKind = "database"
	PortObjectStore     PortKind = "object_store"
	PortKeyManagement   PortKind = "key_management"
	PortIdentity        PortKind = "identity"
	PortTaskEligibility PortKind = "task_eligibility"
	PortTaskVisibility  PortKind = "task_visibility"
	PortEngineProof     PortKind = "engine_proof"
)

// Port 是外部依赖的最小窄端口：分面标识与当前可用性，未配置即失败关闭。
type Port interface {
	Kind() PortKind
	Available() bool
}

// Dependencies 由唯一组合根一次性注入，应用用例不自行构造适配器。
type Dependencies struct {
	Database        Port
	ObjectStore     Port
	KeyManagement   Port
	Identity        Port
	TaskEligibility Port
	TaskVisibility  Port
	EngineProof     Port
}

// RequiredPortKinds 返回必须注入的分面清单，供静态与运行装配自检使用。
func RequiredPortKinds() []PortKind {
	return []PortKind{
		PortDatabase, PortObjectStore, PortKeyManagement, PortIdentity,
		PortTaskEligibility, PortTaskVisibility, PortEngineProof,
	}
}

// UseCases 聚合应用用例；后续能力组按同一注入方式追加，不新增组合根。
type UseCases struct {
	clock Clock
	ports map[PortKind]Port
}

// NewUseCases 通过构造函数注入主库时钟与七个窄端口，缺一分面即拒绝装配。
func NewUseCases(clock Clock, deps Dependencies) (*UseCases, error) {
	if clock == nil {
		return nil, errors.New("缺少主库时钟端口")
	}
	injected := map[PortKind]Port{
		PortDatabase: deps.Database, PortObjectStore: deps.ObjectStore,
		PortKeyManagement: deps.KeyManagement, PortIdentity: deps.Identity,
		PortTaskEligibility: deps.TaskEligibility, PortTaskVisibility: deps.TaskVisibility,
		PortEngineProof: deps.EngineProof,
	}
	ports := make(map[PortKind]Port, len(injected))
	for _, kind := range RequiredPortKinds() {
		port := injected[kind]
		if port == nil || port.Kind() != kind {
			return nil, errors.New("缺少或错配窄端口: " + string(kind))
		}
		ports[kind] = port
	}
	return &UseCases{clock: clock, ports: ports}, nil
}

// PortKinds 返回已注入分面，按顺序稳定输出，便于表驱动断言。
func (u *UseCases) PortKinds() []PortKind {
	if u == nil {
		return nil
	}
	kinds := make([]PortKind, 0, len(u.ports))
	for _, kind := range RequiredPortKinds() {
		if _, ok := u.ports[kind]; ok {
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

// PortAvailable 按分面查询可用性；未配置与未知分面一律按失败关闭处理。
func (u *UseCases) PortAvailable(kind PortKind) bool {
	if u == nil {
		return false
	}
	port, ok := u.ports[kind]
	return ok && port != nil && port.Available()
}

// ValidateScope 在用例边界复核可信作用域，未知作用域一律失败关闭。
func (u *UseCases) ValidateScope(scope domain.Scope) error {
	if u == nil || u.clock == nil {
		return errors.New("应用用例未装配")
	}
	if !scope.Valid() {
		return errors.New("可信作用域不完整")
	}
	return nil
}
