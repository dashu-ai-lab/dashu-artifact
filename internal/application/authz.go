package application

import (
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// OperationRule 是逐操作的待签发占位配置；实际受众与动作值由 Identity 联签责任域提供。
// 缺受众、空白名单或空阶段即不得启动，运行时按 default: DENY 判定。
type OperationRule struct {
	Operation   string
	Audience    string
	Callers     []string
	Action      string
	ObjectScope string
	Phase       string
}

// Grant 是一次阶段证据，只从可信服务上下文构造，绝不取自自报身份头或追踪头。
type Grant struct {
	Service     string
	Audience    string
	Action      string
	ObjectScope string
	Phase       string
	Operation   string
	ExpiresAt   int64
	Verified    bool
}

// AuthzTable 是 14 项正式目录的逐操作规则表，缺省即拒绝。
type AuthzTable struct {
	rules map[string]OperationRule
}

// NewAuthzTable 按 14 项目录构造规则表；非目录操作与候选一律不登记。
func NewAuthzTable(rules []OperationRule) (*AuthzTable, error) {
	table := &AuthzTable{rules: make(map[string]OperationRule, len(rules))}
	for _, rule := range rules {
		if !domain.IsCatalogOperation(rule.Operation) {
			return nil, specconst.New(specconst.Invalid)
		}
		table.rules[rule.Operation] = rule
	}
	if err := table.Validate(); err != nil {
		return nil, err
	}
	return table, nil
}

// Validate 复核 14 项规则齐备且各分面非空；空受众或空白名单即拒绝启动。
func (t *AuthzTable) Validate() error {
	if t == nil || len(t.rules) != domain.CatalogOperationCount {
		return specconst.New(specconst.Internal)
	}
	for _, name := range domain.CatalogOperations {
		rule, ok := t.rules[name]
		if !ok || rule.Audience == "" || len(rule.Callers) == 0 ||
			rule.Action == "" || rule.ObjectScope == "" || rule.Phase == "" {
			return specconst.New(specconst.Internal)
		}
	}
	return nil
}

// Authorize 按「认服务／认动作／认对象／认阶段」逐项核验，任一不符即失败关闭。
// now 由主库时钟给出，资格不缓存、不因排队或等锁延长有效期。
func (t *AuthzTable) Authorize(operation string, grant Grant, now int64) error {
	if t == nil {
		return specconst.New(specconst.Internal)
	}
	rule, ok := t.rules[operation]
	if !ok {
		return specconst.New(specconst.NotFound)
	}
	if !grant.Verified || grant.Service == "" || grant.Audience == "" {
		return specconst.New(specconst.Unauthorized)
	}
	if grant.ExpiresAt <= now {
		return specconst.New(specconst.Expired)
	}
	if !contains(rule.Callers, grant.Service) || grant.Audience != rule.Audience {
		return specconst.New(specconst.Forbidden)
	}
	if grant.Operation != operation || grant.Action != rule.Action ||
		grant.ObjectScope != rule.ObjectScope || grant.Phase != rule.Phase {
		return specconst.New(specconst.Forbidden)
	}
	return nil
}

// TrustedGrant 只由已核验的 mTLS 服务身份与独立受众短期 Bearer 构造阶段证据。
// 不接收请求对象，故自报身份头、租户头与追踪头无法参与授权或作为幂等依据。
func TrustedGrant(service, audience, action, objectScope, phase, operation string,
	expiresAt int64, verified bool) Grant {
	return Grant{
		Service: service, Audience: audience, Action: action,
		ObjectScope: objectScope, Phase: phase, Operation: operation,
		ExpiresAt: expiresAt, Verified: verified,
	}
}

// contains 判定可信服务是否在允许调用方名单内，不比对自报请求头。
func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
