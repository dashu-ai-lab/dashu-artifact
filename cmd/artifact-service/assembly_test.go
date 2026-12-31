package main

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure"
)

// repoRoot 返回工程根，供只读静态断言定位分层源码。
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("取当前目录失败: %v", err)
	}
	return filepath.Dir(filepath.Dir(dir))
}

// goFiles 列出目录内非测试的 Go 源码，避免断言自身文本干扰静态计数。
func goFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取目录失败: %v", err)
	}
	var files []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			files = append(files, filepath.Join(dir, name))
		}
	}
	return files
}

// TestLayering 表驱动复核分层依赖与唯一组合根、单一监听。
func TestLayering(t *testing.T) {
	root := repoRoot(t)
	// 本仓完整模块前缀属业务代码库，不因首段含 github.com 计入第三方 SDK 红线。
	localPrefix := "github.com/dashu-ai-lab/dashu-artifact/"
	cases := []struct {
		name      string
		dir       string
		forbidden []string
	}{
		{
			name: "domain 不导入 transport 或 infrastructure",
			dir:  filepath.Join(root, "internal", "domain"),
			forbidden: []string{
				"github.com/dashu-ai-lab/dashu-artifact/internal/transport",
				"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure",
			},
		},
		{
			name:      "transport 不直操作数据库",
			dir:       filepath.Join(root, "internal", "transport"),
			forbidden: []string{"database/sql", "github.com/jackc/pgx"},
		},
		{
			name:      "domain 不含第三方 SDK 对象",
			dir:       filepath.Join(root, "internal", "domain"),
			forbidden: []string{"github.com/", "golang.org/", "database/sql"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, file := range goFiles(t, tc.dir) {
				set := token.NewFileSet()
				parsed, err := parser.ParseFile(set, file, nil, parser.ImportsOnly)
				if err != nil {
					t.Fatalf("解析源码失败 %s: %v", file, err)
				}
				for _, item := range parsed.Imports {
					path := strings.Trim(item.Path.Value, `"`)
					for _, banned := range tc.forbidden {
						if banned == "github.com/" && strings.HasPrefix(path, localPrefix) {
							continue
						}
						if strings.Contains(path, banned) {
							t.Fatalf("分层违规 %s 导入 %s", file, path)
						}
					}
				}
			}
		})
	}
	t.Run("无第二组合根或监听", func(t *testing.T) {
		counts := map[string]int{"func main(": 0, "ListenAndServe(": 0, "&http.Server{": 0}
		for _, file := range goFiles(t, filepath.Join(root, "cmd", "artifact-service")) {
			body, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("读取源码失败: %v", err)
			}
			for key := range counts {
				counts[key] += strings.Count(string(body), key)
			}
		}
		for key, want := range map[string]int{"func main(": 1, "ListenAndServe(": 1, "&http.Server{": 1} {
			if counts[key] != want {
				t.Fatalf("%s 计数 %d，期望 %d", key, counts[key], want)
			}
		}
	})
}

// TestAssemble 复核唯一组合根的构造函数注入结果可装配。
func TestAssemble(t *testing.T) {
	handler, err := assemble(testConfig(t))
	if err != nil {
		t.Fatalf("装配失败: %v", err)
	}
	if handler == nil {
		t.Fatal("装配返回空处理器")
	}
}

// TestInjectedPorts 表驱动复核七个分面均由构造函数注入且未配置时失败关闭。
func TestInjectedPorts(t *testing.T) {
	useCases, err := newUseCases(Config{})
	if err != nil {
		t.Fatalf("注入失败: %v", err)
	}
	required := application.RequiredPortKinds()
	if len(useCases.PortKinds()) != len(required) {
		t.Fatalf("注入分面 %d 个，期望 %d 个", len(useCases.PortKinds()), len(required))
	}
	for _, kind := range required {
		t.Run(string(kind), func(t *testing.T) {
			found := false
			for _, injected := range useCases.PortKinds() {
				if injected == kind {
					found = true
				}
			}
			if !found {
				t.Fatalf("缺少分面 %s", kind)
			}
			if useCases.PortAvailable(kind) {
				t.Fatalf("未配置分面 %s 不应可用", kind)
			}
		})
	}
	t.Run("缺少分面即拒绝", func(t *testing.T) {
		empty := application.Dependencies{}
		_, err := application.NewUseCases(infrastructure.SystemClock{}, empty)
		if err == nil {
			t.Fatal("空依赖不应装配成功")
		}
	})
}

// TestNamedConstants 表驱动复核具名常量只固化可证值、候选保持未配置哨兵。
func TestNamedConstants(t *testing.T) {
	cases := []struct {
		name string
		got  int
		want int
	}{
		{"清单上限", domain.ManifestBodyLimitBytes, 65_536},
		{"摘要长度", domain.DigestTotalChars, len(domain.DigestPrefix) + domain.DigestHexLength},
		{"正式目录", domain.CatalogOperationCount, 14},
		{"私有候选", domain.CandidateRouteCount, 3},
		{"票据时效未冻结", domain.TicketTTLUnset, 0},
		{"复查预算未冻结", domain.StreamRecheckBudgetUnset, 0},
		{"防重期未冻结", domain.IdempotencyRetentionUnset, 0},
		{"容量阈值未冻结", domain.LargeObjectThresholdUnset, 0},
		{"出站超时未冻结", domain.OutboundTimeoutUnset, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Fatalf("取值 %d，期望 %d", tc.got, tc.want)
			}
		})
	}
}
