package main

import (
	"crypto/x509"
	"encoding/pem"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// 独立前缀与候选开关数量；候选一律默认 false，不设线上默认阈值。
const (
	configPrefix       = "DASHU_ARTIFACT_"
	candidateSwitchNum = 6
)

// 演示凭据与危险取值只允许出现在配置校验的拒绝逻辑中，不容许装配回退。
var forbiddenValues = []string{"demo-", "demo_", "example.com", "fixed-password", "mockToken"}

// CandidateSwitches 是 D10 的六个显式候选开关，全部默认 false。
type CandidateSwitches struct {
	WorkflowClosure      bool
	AcceptanceHold       bool
	BackgroundCandidate  bool
	LocalMultiFile       bool
	ObjectBranch         bool
	ExtendedReadContract bool
}

// Config 只从独立前缀的启动配置读取；受众与动作值为待签发占位，不硬编码已签发值。
type Config struct {
	ListenAddress      string
	Audience           string
	ActionWhitelist    []string
	AllowedCallers     []string
	DSN                string
	LeafCertPEM        string
	CAPEM              string
	IdentityURL        string
	TaskEligibilityURL string
	TaskVisibilityURL  string
	EngineProofURL     string
	ObjectEndpoint     string
	KMSRef             string
	OutboundTimeout    time.Duration
	Candidates         CandidateSwitches
}

// Load 从独立前缀读取配置；未设置的候选开关保持 false，非法布尔值按失败关闭处理。
func Load() Config {
	cfg := Config{
		ListenAddress:      env("LISTEN_ADDRESS"),
		Audience:           env("AUDIENCE"),
		ActionWhitelist:    splitList(env("ACTION_WHITELIST")),
		AllowedCallers:     splitList(env("ALLOWED_CALLERS")),
		DSN:                env("DSN"),
		LeafCertPEM:        env("LEAF_CERT_PEM"),
		CAPEM:              env("CA_PEM"),
		IdentityURL:        env("IDENTITY_URL"),
		TaskEligibilityURL: env("TASK_ELIGIBILITY_URL"),
		TaskVisibilityURL:  env("TASK_VISIBILITY_URL"),
		EngineProofURL:     env("ENGINE_PROOF_URL"),
		ObjectEndpoint:     env("OBJECT_ENDPOINT"),
		KMSRef:             env("KMS_REF"),
	}
	timeout, err := strconv.Atoi(env("OUTBOUND_TIMEOUT_MS"))
	if err == nil && timeout > 0 {
		cfg.OutboundTimeout = time.Duration(timeout) * time.Millisecond
	}
	cfg.Candidates = CandidateSwitches{
		WorkflowClosure:      boolEnv("ENABLE_WORKFLOW_CLOSURE"),
		AcceptanceHold:       boolEnv("ENABLE_ACCEPTANCE_HOLD"),
		BackgroundCandidate:  boolEnv("ENABLE_BACKGROUND_CANDIDATE"),
		LocalMultiFile:       boolEnv("ENABLE_LOCAL_MULTI_FILE"),
		ObjectBranch:         boolEnv("ENABLE_OBJECT_BRANCH"),
		ExtendedReadContract: boolEnv("ENABLE_EXTENDED_READ_CONTRACTS"),
	}
	return cfg
}

// env 只读独立前缀键，杜绝自报身份头或公共环境变量参与装配。
func env(key string) string { return os.Getenv(configPrefix + key) }

// boolEnv 严格解析显式开关；缺失或非法值一律视为 false。
func boolEnv(key string) bool {
	value, err := strconv.ParseBool(env(key))
	return err == nil && value
}

// splitList 解析逗号分隔的占位动作表，丢弃空项。
func splitList(value string) []string {
	var items []string
	for _, item := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			items = append(items, trimmed)
		}
	}
	return items
}

// Validate 静态校验启动参数；缺受众、空白名单、坏证书或演示凭据即拒绝启动。
func (c Config) Validate() error {
	if c.Audience == "" || len(c.ActionWhitelist) != domain.CatalogOperationCount ||
		len(c.AllowedCallers) == 0 || c.DSN == "" ||
		c.OutboundTimeout <= 0 || c.ListenAddress == "" {
		return specconst.New(specconst.Internal)
	}
	if !uniqueNonEmpty(c.ActionWhitelist) || !uniqueNonEmpty(c.AllowedCallers) {
		return specconst.New(specconst.Internal)
	}
	for _, value := range c.allValues() {
		if containsForbidden(value) {
			return specconst.New(specconst.Internal)
		}
	}
	for _, body := range []string{c.LeafCertPEM, c.CAPEM} {
		if !validCertificatePEM(body) {
			return specconst.New(specconst.Internal)
		}
	}
	for _, address := range []string{c.IdentityURL, c.TaskEligibilityURL,
		c.TaskVisibilityURL, c.EngineProofURL} {
		if !validHTTPSURL(address) {
			return specconst.New(specconst.Internal)
		}
	}
	return nil
}

// allValues 汇总需检查的配置取值，便于演示凭据回退的集中拒绝。
func (c Config) allValues() []string {
	values := []string{c.Audience, c.DSN, c.IdentityURL, c.TaskEligibilityURL,
		c.TaskVisibilityURL, c.EngineProofURL, c.ObjectEndpoint, c.KMSRef,
		c.LeafCertPEM, c.CAPEM}
	values = append(values, c.ActionWhitelist...)
	return append(values, c.AllowedCallers...)
}

// containsForbidden 判定是否出现演示凭据或不受信任示例地址。
func containsForbidden(value string) bool {
	lower := strings.ToLower(value)
	for _, token := range forbiddenValues {
		if strings.Contains(lower, strings.ToLower(token)) {
			return true
		}
	}
	return false
}

// validCertificatePEM 要求固定 PEM 可解析为 X.509 证书，不回退到演示凭据或本地文件。
func validCertificatePEM(body string) bool {
	block, _ := pem.Decode([]byte(body))
	if block == nil {
		return false
	}
	_, err := x509.ParseCertificate(block.Bytes)
	return err == nil
}

// validHTTPSURL 要求外部权威基址为固定 HTTPS 地址，不放行重定向或明文基址。
func validHTTPSURL(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && parsed.Scheme == "https" && parsed.Host != ""
}

// uniqueNonEmpty 校验占位动作表无空项或重复项。
func uniqueNonEmpty(values []string) bool {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			return false
		}
		seen[value] = true
	}
	return true
}

// EnabledCandidates 返回显式开启的候选数，供默认 14 项目录清点使用。
func (c Config) EnabledCandidates() int {
	flags := []bool{
		c.Candidates.WorkflowClosure, c.Candidates.AcceptanceHold,
		c.Candidates.BackgroundCandidate, c.Candidates.LocalMultiFile,
		c.Candidates.ObjectBranch, c.Candidates.ExtendedReadContract,
	}
	count := 0
	for _, flag := range flags {
		if flag {
			count++
		}
	}
	return count
}
