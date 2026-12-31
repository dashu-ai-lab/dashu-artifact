package main

import (
	"net/http"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure/cryptography"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure/engineproofhttp"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure/identityhttp"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure/objectstore"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure/postgres"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure/taskauthorityhttp"
	"github.com/dashu-ai-lab/dashu-artifact/internal/transport"
)

// assemble 是唯一组合根：先校验配置，再经构造函数注入窄端口，最后交给传输层。
// 不监听、不迁移、不调用工具，故 --check-assembly 可复用同一安全装配。
func assemble(cfg Config) (http.Handler, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	useCases, err := newUseCases(cfg)
	if err != nil {
		return nil, err
	}
	authz, err := application.NewAuthzTable(authzRules(cfg))
	if err != nil {
		return nil, err
	}
	// 候选只由独立前缀的显式开关注册；默认 false 时清单仍只有 14 项正式目录。
	return transport.NewMux(transport.Options{UseCases: useCases, Authz: authz,
		Catalog: transport.CatalogOptions{CandidateEnable: cfg.EnabledCandidates() > 0}})
}

// newUseCases 一次注入数据库、对象、KMS 与四个外部权威客户端分面。
// 配置值来自独立前缀；未配置的分面由适配器按失败关闭返回不可用。
func newUseCases(cfg Config) (*application.UseCases, error) {
	deps := application.Dependencies{
		Database:        postgres.New(cfg.DSN),
		ObjectStore:     objectstore.New(cfg.ObjectEndpoint),
		KeyManagement:   cryptography.New(cfg.KMSRef),
		Identity:        identityhttp.New(cfg.IdentityURL),
		TaskEligibility: taskauthorityhttp.NewEligibility(cfg.TaskEligibilityURL),
		TaskVisibility:  taskauthorityhttp.NewVisibility(cfg.TaskVisibilityURL),
		EngineProof:     engineproofhttp.New(cfg.EngineProofURL),
	}
	return application.NewUseCases(infrastructure.SystemClock{}, deps)
}

// authzRules 把待签发占位配置展开为 14 项逐操作规则；不硬编码已签发受众或动作值。
func authzRules(cfg Config) []application.OperationRule {
	rules := make([]application.OperationRule, 0, len(domain.CatalogOperations))
	for index, operation := range domain.CatalogOperations {
		rules = append(rules, application.OperationRule{
			Operation:   operation,
			Audience:    cfg.Audience,
			Callers:     cfg.AllowedCallers,
			Action:      cfg.ActionWhitelist[index],
			ObjectScope: "placeholder-scope:" + operation,
			Phase:       "placeholder-phase:" + operation,
		})
	}
	return rules
}
