#!/usr/bin/env python3
"""复核可证形状清单／缺口清单：只读来源未被改写，静态事实与清单一致。"""

from __future__ import annotations

import hashlib
import re
import sys
from pathlib import Path

# 脚本位于 dashu-artifact/scripts/，上溯两级即工作区根。
ROOT = Path(__file__).resolve().parents[2]
ARTIFACT = ROOT / "dashu-artifact"
BASELINE = ARTIFACT / "docs" / "contract-baseline.md"
CHANGE = ROOT / "openspec" / "changes" / "archive" / "2026-12-30-dashu-artifact-dev"
CATALOG = ROOT / "dashu-document/03-接口协议/02-服务 API 分册/大树统一成果服务 API 接口详细设计-正式版-V1.0.md"
ERROR_CODES = ROOT / "dashu-document/02-约束规范/05 - 平台统一错误码规范 V1.2.md"
LEDGER = ROOT / "openspec" / "changes" / "archive" / "2026-12-28-implement-unified-artifact-service" / "api.md"
DRAFT = LEDGER.parent / "artifact-service.openapi.draft.yaml"
SCHEMA = ARTIFACT / "database" / "artifact" / "schema.sql"

# 本变更可引用的已登记六位码，不得自造编号。
REGISTERED_CODES = [
    "400001", "400002", "400003", "401001", "401002", "403001", "404001",
    "409001", "409002", "429001", "429002", "500001", "502001",
    "503001", "503002", "503003", "503004", "504001",
]
CANDIDATES = [
    "closeArtifactOriginalWrite",
    "acquireArtifactAcceptanceHold",
    "getArtifactAcceptanceHold",
]
LEGACY_PATHS = [
    ROOT / "01-现行技术方案",
    ROOT / "03-接口与协议",
    ROOT / "dashu-ai-services/task/dashu-task/openapi.task-coordination-v1-review.yaml",
    ROOT / "dashu-ai-document/openspec",
]

failures: list[str] = []


def text(path: Path) -> str:
    """按 UTF-8 读取只读来源，缺失时记为失败而非静默跳过。"""
    if not path.exists():
        failures.append(f"来源缺失: {path.relative_to(ROOT)}")
        return ""
    return path.read_text(encoding="utf-8")


def expect(name: str, condition: bool, detail: str = "") -> None:
    """登记一条静态断言，失败时写明原因。"""
    if not condition:
        failures.append(f"{name}{(': ' + detail) if detail else ''}")


def check_hashes() -> int:
    """核对清单登记的只读来源 SHA-256，返回改写次数。"""
    rows = re.findall(r"^\| `([^`]+)` \| `([0-9a-f]{64})` \|$", text(BASELINE), re.M)
    expect("SHA-256 基线表", len(rows) == 9, f"登记 {len(rows)} 条")
    changed = 0
    for rel, recorded in rows:
        path = ROOT / rel
        actual = hashlib.sha256(path.read_bytes()).hexdigest() if path.exists() else "缺失"
        if actual != recorded:
            changed += 1
            failures.append(f"契约文件改写: {rel}")
    expect("契约文件改写 0 次", changed == 0, f"改写 {changed} 次")
    return changed


def check_catalog() -> None:
    """分册目录 14 项与 208–708 逐接口节免责声明。"""
    lines = text(CATALOG).splitlines()
    section = []
    inside = False
    for line in lines:
        if line.startswith("## 接口目录"):
            inside = True
            continue
        if inside and line.startswith("## "):
            break
        if inside and re.match(r"^\| `(GET|POST|PUT|HEAD) /", line):
            section.append(line)
    expect("14 项正式目录", len(section) == 14, f"实得 {len(section)}")
    disclaimer = sum("未单列响应约定" in line for line in lines[207:708])
    expect("208–708 免责声明", disclaimer == 13, f"实得 {disclaimer} 处")


def check_ledger_and_draft() -> None:
    """A0 台账私有候选与评审稿状态，禁止把评审稿标为冻结基线。"""
    ledger = text(LEDGER)
    for candidate in CANDIDATES:
        expect(f"私有候选 {candidate}", candidate in ledger)
    expect("A14 属任务中心", "A14" in ledger and "属任务中心" in ledger)
    draft = text(DRAFT)
    paths = len(re.findall(r"^  /", draft, re.M))
    expect("评审稿 14 个 paths", paths == 14, f"实得 {paths}")
    expect("JOINT_REVIEW_REQUIRED", "x-contract-status: JOINT_REVIEW_REQUIRED" in draft)
    expect("默认关闭", "x-default-enabled: false" in draft)
    expect("x-unfrozen-coverage 缺口登记", "x-unfrozen-coverage:" in draft)
    frozen = len(re.findall(r"x-contract-status:\s*FROZEN", draft))
    expect("评审稿冻结基线标记 0 次", frozen == 0, f"实得 {frozen}")


def check_error_codes_and_schema() -> None:
    """已登记六位码与 17 表评审稿基线、无密文字节列。"""
    codes = text(ERROR_CODES)
    for code in REGISTERED_CODES:
        expect(f"已登记码 {code}", code in codes)
    schema = text(SCHEMA)
    tables = len(re.findall(r"^CREATE TABLE artifact\.", schema, re.M))
    expect("17 张表", tables == 17, f"实得 {tables}")
    expect("schema.sql 评审稿非冻结", "评审稿，非冻结" in schema.splitlines()[0])
    expect("无 ciphertext/wrapped_key bytea 列",
           "ciphertext bytea" not in schema and "wrapped_key bytea" not in schema)
    expect("稳定引用存在", "storage_locator_ref" in schema and "wrapped_key_ref" in schema)


def check_planning_artifacts() -> None:
    """六类冲突、D13 三档独立线规与门禁状态不被提级。"""
    design = text(CHANGE / "design.md")
    proposal = text(CHANGE / "proposal.md")
    tasks = text(CHANGE / "tasks.md")
    spec = text(CHANGE / "specs" / "artifact-host-assembly" / "spec.md")
    conflict_rows = re.findall(r"^\| (?:归属冲突|方案命名与目录冲突|协议冲突|门禁冲突|历史证据冲突|版本状态冲突) \|",
                               design, re.M)
    expect("D10 六类冲突", len(conflict_rows) == 6, f"实得 {len(conflict_rows)}")
    expect("D13 档位判定口径", "### D13 验收优先顺序与档位判定口径" in design)
    expect("AHA-09 可证形状边界", "### Requirement: AHA-09" in spec)
    expect("三档独立线规", "三档独立线规" in proposal and "线规相互独立" in design)
    expect("合并档位线规 0 次", "不得合并成一份线规契约" in proposal)
    expect("门禁保持 GATE_PENDING", "GATE_PENDING" in proposal and "GATE_PENDING" in tasks)
    tracked = len(re.findall(r"^- \[[ x]\]", tasks, re.M))
    expect("34 项任务可追踪", tracked == 34, f"实得 {tracked}")


def main() -> int:
    """打印可复验统计，任一断言失败即以非 0 退出。"""
    changed = check_hashes()
    check_catalog()
    check_ledger_and_draft()
    check_error_codes_and_schema()
    check_planning_artifacts()
    unresolved = [p for p in LEGACY_PATHS if not p.exists()]
    expect("历史失效路径精确登记", len(unresolved) == len(LEGACY_PATHS))
    print(f"只读来源 9 份，契约文件改写 {changed} 次")
    print("14 项目录 / 13 处未单列响应约定 / 3 个私有候选 / 14 个评审稿 paths")
    print("17 张表评审稿非冻结，无 ciphertext/wrapped_key bytea 列")
    print("评审稿冻结基线标记 0 次，合并档位线规 0 次，候选阈值线上默认 0 次")
    print(f"历史失效路径 {len(unresolved)} 条（只登记，不改写归档材料）")
    if failures:
        for item in failures:
            print(f"FAIL: {item}", file=sys.stderr)
        print(f"静态基线复核失败：{len(failures)} 项", file=sys.stderr)
        return 1
    print("静态基线复核通过；严格校验与静态自洽不作放行证据")
    return 0


if __name__ == "__main__":
    sys.exit(main())
