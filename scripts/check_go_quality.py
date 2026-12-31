#!/usr/bin/env python3
"""可复验的 Go 质量与分层静态门禁（04 规范 §5、设计 D11）。

只检查本工程手写 Go，输出逐项统计；违规时以非零码退出。
不作为真实联验、结构冻结、生产放行或门禁提级证据。
"""

from __future__ import annotations

import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SCOPES = ("cmd/artifact-service", "internal/domain", "internal/application",
          "internal/infrastructure", "internal/transport", "internal/platform")
MAX_COLUMNS = 120
MAX_FUNCTION_LINES = 80
MIN_CHINESE_RATIO = 0.30
CHINESE = re.compile(r"[\u4e00-\u9fff]")
LAYER_RULES = {
    "internal/domain": (r"net/http|database/sql|pgx|github\.com/(?!dashu-ai-lab/dashu-artifact/)|internal/(transport|infrastructure)",),
    "internal/application": (r"internal/(transport|infrastructure)|database/sql|pgx|net/http|\.Header",),
    "internal/transport": (r"database/sql|pgx|internal/infrastructure",),
    "internal/platform": (r"internal/(application|domain|infrastructure)",),
}
PRODUCTION_FORBIDDEN = ("gomonkey", "example.com", "fixed-password", "demo-token", "mockToken")


def go_files() -> list[Path]:
    """列出新分层目录下全部手写 Go 源码，含测试代码。"""
    return sorted(p for scope in SCOPES for p in (ROOT / scope).rglob("*.go"))


def check_gofmt(files: list[Path]) -> list[str]:
    """gofmt 必须无差异，否则行列统计不可比。"""
    out = subprocess.run(["gofmt", "-l", *map(str, files)], capture_output=True, text=True, check=False)
    return [f"gofmt: {line}" for line in out.stdout.splitlines() if line]


def check_functions(path: Path, lines: list[str], stats: dict[str, int]) -> list[str]:
    """按花括号深度统计函数物理行，包含空行与注释。"""
    issues: list[str] = []
    start: int | None = None
    depth = 0
    for number, line in enumerate(lines, 1):
        if re.match(r"^func\s", line):
            start, depth = number, line.count("{") - line.count("}")
        elif start is not None:
            depth += line.count("{") - line.count("}")
            if depth <= 0:
                length = number - start + 1
                stats["max_function_lines"] = max(stats["max_function_lines"], length)
                if length > MAX_FUNCTION_LINES:
                    issues.append(f"{path.relative_to(ROOT)}:{start} function lines={length}")
                start = None
    return issues


def check_lines(files: list[Path]) -> tuple[list[str], dict[str, int]]:
    """按 Tab 8 列制表位统计行宽、函数长度与中文有效注释。"""
    issues: list[str] = []
    stats = {"files": len(files), "lines": 0, "comments": 0, "chinese_comments": 0,
             "functions": 0, "max_function_lines": 0, "max_columns": 0}
    for path in files:
        lines = path.read_text(encoding="utf-8").splitlines()
        stats["lines"] += len(lines)
        for number, line in enumerate(lines, 1):
            columns = len(line.expandtabs(8))
            stats["max_columns"] = max(stats["max_columns"], columns)
            if columns > MAX_COLUMNS:
                issues.append(f"{path.relative_to(ROOT)}:{number} columns={columns}")
            if line.strip().startswith("//"):
                stats["comments"] += 1
                if CHINESE.search(line):
                    stats["chinese_comments"] += 1
        stats["functions"] += len([line for line in lines if re.match(r"^func\s", line)])
        issues.extend(check_functions(path, lines, stats))
    return issues, stats


def check_named_constants(files: list[Path]) -> list[str]:
    """业务常值须在 const/var 声明确名；块外的多位数字字面视为违规。"""
    issues: list[str] = []
    literal = re.compile(r"(?<![\w.])\d{3,}(?![\w.])")
    for path in files:
        if path.name.endswith("_test.go"):
            continue
        in_block = False
        for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
            code = line.split("//", 1)[0]
            stripped = code.strip()
            if stripped.startswith(("const (", "const\t(", "var (", "var\t(")):
                in_block = True
            elif in_block and stripped == ")":
                in_block = False
            if in_block or not stripped or stripped.startswith("//"):
                continue
            if literal.search(code):
                issues.append(f"{path.relative_to(ROOT)}:{number} unnamed business constant")
    return issues


def check_layers(files: list[Path]) -> list[str]:
    """静态分层断言；真实依赖另由 go build/go vet 复核。"""
    issues: list[str] = []
    for path in files:
        rel = path.relative_to(ROOT).as_posix()
        text = path.read_text(encoding="utf-8")
        if "gomonkey" in text:
            issues.append(f"{rel}: gomonkey is forbidden")
        if path.name.endswith("_test.go"):
            continue
        for scope, rules in LAYER_RULES.items():
            if not rel.startswith(scope + "/"):
                continue
            for rule in rules:
                if re.search(rule, text):
                    issues.append(f"{rel}: forbidden dependency /{rule}/")
    return issues


def check_production_assembly(files: list[Path]) -> list[str]:
    """生产入口不得含演示凭据、公开 /api/v2 或第二监听。"""
    issues: list[str] = []
    for path in files:
        rel = path.relative_to(ROOT).as_posix()
        if not rel.startswith("cmd/") or path.name.endswith("_test.go"):
            continue
        code = "\n".join(line for line in path.read_text(encoding="utf-8").splitlines()
                         if not line.strip().startswith("//") and "forbiddenValues = " not in line)
        for token in PRODUCTION_FORBIDDEN:
            if token in code:
                issues.append(f"{rel}: production assembly contains {token}")
        if "/api/v2" in code:
            issues.append(f"{rel}: public /api/v2 route")
    entry = ROOT / "cmd" / "artifact-service" / "main.go"
    if not entry.exists() or entry.read_text(encoding="utf-8").count("ListenAndServe") != 1:
        issues.append("cmd/artifact-service/main.go: not a single listener")
    return issues


def main() -> int:
    """打印可复验统计，任一违规即以非 0 退出。"""
    files = go_files()
    issues = check_gofmt(files)
    line_issues, stats = check_lines(files)
    issues += line_issues + check_named_constants(files) + check_layers(files)
    issues += check_production_assembly(files)
    ratio = stats["chinese_comments"] / stats["comments"] if stats["comments"] else 0.0
    print("Go 质量统计（新分层）")
    for key in ("files", "lines", "comments", "chinese_comments", "functions", "max_function_lines",
                "max_columns"):
        print(f"  {key}: {stats[key]}")
    print(f"  chinese_comment_ratio: {ratio:.3f} (min {MIN_CHINESE_RATIO:.2f})")
    print(f"  max_columns: {MAX_COLUMNS}, max_function_lines: {MAX_FUNCTION_LINES}")
    if ratio < MIN_CHINESE_RATIO:
        issues.append(f"chinese_comment_ratio={ratio:.3f} below {MIN_CHINESE_RATIO:.2f}")
    print(f"  violations: {len(issues)}")
    for issue in issues:
        print("  -", issue)
    return 1 if issues else 0


if __name__ == "__main__":
    sys.exit(main())
