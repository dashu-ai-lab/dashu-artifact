#!/usr/bin/env python3
"""复核 17 表评审稿基线与方案 §7.1 的 18 行＋3 行逻辑契约映射。

只读核对，不改 DDL 正文；静态计数只作材料与结构自洽证据，不宣称结构冻结或放行。
"""

from __future__ import annotations

import hashlib
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SCHEMA = ROOT / "database" / "artifact" / "schema.sql"
CHANGE = ROOT.parent / "openspec" / "changes" / "archive" / "2026-12-30-dashu-artifact-dev"
MAPPING = ROOT.parent / "openspec" / "changes" / "archive" / "2026-12-29-dashu-artifact-db" / "design.md"
CHINESE = re.compile(r"[\u4e00-\u9fff]")

# 方案 §7.1 的 18 行最小表粒度逐行核对到 17 表；audit_outbox 是默认关闭候选。
ROW_MAPPING = {
    "submission": "submission",
    "submission_item": "submission_item",
    "upload_part": "upload_part",
    "inline_payload": "upload_part",
    "object_part_fact": "upload_part",
    "artifact": "artifact",
    "artifact_version": "artifact_version",
    "artifact_operation": "artifact_operation",
    "artifact_head_decision": "artifact_head_decision",
    "content_verification": "content_verification",
    "storage_quota": "storage_quota",
    "storage_reservation": "storage_reservation",
    "commitment": "commitment",
    "access_ticket": "access_ticket",
    "key_envelope": "key_envelope",
    "retention_hold": "retention_hold",
    "retention_event": "retention_event",
    "audit_outbox": None,
}

# 三行跨纪元／来源／完整性逻辑契约的落点，不按行建表。
CONTRACT_MAPPING = {
    "执行提交围栏": ("execution_fence", "execution_fence"),
    "成果来源事实": ("submission_item", "source_set_digest"),
    "完整性查证": ("integrity_check", "integrity_check"),
}

failures: list[str] = []


def expect(name: str, condition: bool, detail: str = "") -> None:
    """登记一条静态断言，失败时写明原因。"""
    if not condition:
        failures.append(f"{name}{(': ' + detail) if detail else ''}")


def check_structure(lines: list[str]) -> dict[str, int]:
    """统计表、行上中文注释、命名约束与显式索引，核对静态口径不变。"""
    stats = {"tables": 0, "inline_comments": 0, "indexes": 0,
             "comment_on_table": 0, "comment_on_column": 0, "bytea": 0}
    for prefix, key in (("pk_", "pk"), ("uk_", "uk"), ("ck_", "ck"), ("fk_", "fk")):
        stats[key] = sum("CONSTRAINT " + prefix in line for line in lines)
    inside = False
    for line in lines:
        if line.startswith("CREATE TABLE "):
            inside = True
            stats["tables"] += 1
            continue
        if inside and line.strip() == ");":
            inside = False
            continue
        if inside and line.strip().startswith("--") and CHINESE.search(line):
            stats["inline_comments"] += 1
        stats["indexes"] += bool(re.match(r"^CREATE (UNIQUE )?INDEX ", line))
        stats["comment_on_table"] += line.startswith("COMMENT ON TABLE ")
        stats["comment_on_column"] += line.startswith("COMMENT ON COLUMN ")
        stats["bytea"] += bool(re.search(r"\bbytea\b", line))
    expected = {"tables": 17, "inline_comments": 242, "pk": 17, "uk": 16,
                "ck": 114, "fk": 19, "indexes": 16,
                "comment_on_table": 17, "comment_on_column": 0, "bytea": 0}
    for key, want in expected.items():
        expect(f"静态口径 {key}", stats[key] == want, f"实得 {stats[key]}，期望 {want}")
    expect("评审稿非冻结", "评审稿，非冻结" in lines[0])
    return stats


def check_mapping(text: str) -> None:
    """逐行核对 18 行逻辑记录与 3 行契约；映射落点必须在现有 17 表内。"""
    tables = set(re.findall(r"^CREATE TABLE artifact\.(\w+)", text, re.M))
    expect("映射表存在", MAPPING.exists())
    for row, target in ROW_MAPPING.items():
        if target is None:
            expect("audit_outbox 候选默认关闭", "CREATE TABLE artifact.audit_outbox" not in text)
            continue
        expect(f"§7.1 {row} 落到 {target}", target in tables)
    for name, (table, token) in CONTRACT_MAPPING.items():
        expect(f"契约 {name} 落到 {table}", table in tables)
        expect(f"契约 {name} 含 {token}", token in text)
    expect("execution_fence 不含 epoch 唯一", "uk_execution_fence_coords" in text)
    expect("无 ciphertext/wrapped_key bytea 列",
           "ciphertext bytea" not in text and "wrapped_key bytea" not in text)
    if MAPPING.exists():
        mapping = MAPPING.read_text(encoding="utf-8")
        for row in ROW_MAPPING:
            expect(f"归档映射登记 {row}", row in mapping)
        for name in CONTRACT_MAPPING:
            expect(f"归档映射登记契约 {name}", name in mapping)


def check_differences() -> None:
    """登记历史入口与 BYTEA 措辞差异，措辞订正另立 doc-only 变更。"""
    design = (CHANGE / "design.md").read_text(encoding="utf-8")
    proposal = (CHANGE / "proposal.md").read_text(encoding="utf-8")
    expect("§2.2/§7.1 历史入口差异", "§2.2" in design and "§7.1" in design)
    expect("§4.1 小对象 BYTEA 差异", "BYTEA" in design or "BYTEA" in proposal)
    expect("措辞订正另立 doc-only", "措辞订正另立 doc-only 变更" in design)
    expect("门禁保持 GATE_PENDING", "GATE_PENDING" in design)


def main() -> int:
    """打印可复验统计，任一不符即以非 0 退出。"""
    content = SCHEMA.read_text(encoding="utf-8")
    lines = content.splitlines()
    stats = check_structure(lines)
    check_mapping(content)
    check_differences()
    digest = hashlib.sha256(SCHEMA.read_bytes()).hexdigest()
    expect("DDL 正文改写 0 次", digest == "d417f4b9df41eb2078b1ba90c050c3e55a04762af6e723030436ab74736f5f78")
    print("17 表评审稿静态基线")
    print(f"  表 {stats['tables']}／行上中文注释 {stats['inline_comments']}（对应 242 字段）")
    print(f"  命名约束 166（pk 17 / uk 16 / ck 114 / fk 19）／显式索引 {stats['indexes']}")
    print(f"  COMMENT ON TABLE {stats['comment_on_table']}／COMMENT ON COLUMN "
          f"{stats['comment_on_column']}／bytea {stats['bytea']}")
    print("方案 §7.1 的 18 行＋3 行逻辑契约逐行核对到 17 表，audit_outbox 为默认关闭候选")
    print("DDL 正文改写 0 次；措辞订正另立 doc-only 变更，门禁保持 GATE_PENDING")
    if failures:
        for item in failures:
            print(f"FAIL: {item}", file=sys.stderr)
        print(f"静态基线复核失败：{len(failures)} 项", file=sys.stderr)
        return 1
    print("静态自洽通过；不作责任域联签、结构冻结或生产放行证据")
    return 0


if __name__ == "__main__":
    sys.exit(main())
