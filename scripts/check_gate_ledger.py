#!/usr/bin/env python3
"""8.2 门禁台账可复验静态核对（APA-08／D10／D13）。

只核对本工程 docs/gate-ledger.md 的登记完整性与不提级约束，不改任何责任域材料。
"""

from __future__ import annotations

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
LEDGER = ROOT / "docs" / "gate-ledger.md"

IDS = (
    [f"F{i:02d}" for i in range(1, 8)]
    + [f"R{i}" for i in range(1, 9)]
    + [f"RA-G{i}" for i in range(1, 6)]
    + [f"ASDB-Q{i}" for i in range(1, 6)]
    + [f"ASDB-G{i}" for i in range(1, 4)]
    + ["Q3", "Q6", "IDEM-02", "REV-03", "P0-BG", "REL-05", "REL-06",
       "REL-11/12", "§9.2 验收矩阵（14 行）"]
)
CONFLICTS = ("归属冲突", "方案命名与目录冲突", "协议冲突", "门禁冲突",
             "历史证据冲突", "版本状态冲突")
FIRST_DELIVERABLES = (
    "统一成果＋运维＋数据库负责人＋安全的归属签认单",
    "`INLINE` 密文字节承载与 KMS 包封策略",
    "未定义形状的裁定来源与联签结论",
)
DECISION_SCOPE = (
    "不裁定对象 SDK／桶与受众／动作实际值、只放待签发占位配置",
    "65,536 字节清单上限按已确认取舍实现",
    "A0 → A1 → A4 小文本 + A6 最小读回",
)
FORBIDDEN = ("artifact.write", "artifact.background.write", "/api/v2",
             "GATE_PASSED", "- [x]", "已通过", "已放行", "已签认完成")


def rows(text: str) -> list[list[str]]:
    """只取 §2 台账区块的六列数据行，标题与分隔行不计。"""
    section = text.split("## 2. 待决／GATE_PENDING 条目台账", 1)[1]
    section = section.split("## 3.", 1)[0]
    result = []
    for line in section.splitlines():
        if not line.startswith("|"):
            continue
        cells = [cell.strip() for cell in line.strip().strip("|").split("|")]
        if len(cells) == 6 and cells[0] not in ("编号",) and not cells[0].startswith("---"):
            result.append(cells)
    return result


def main() -> int:
    """打印可复验统计，任一违规即以非 0 退出。"""
    if not LEDGER.exists():
        print("缺 docs/gate-ledger.md")
        return 1
    text = LEDGER.read_text(encoding="utf-8")
    issues: list[str] = []
    entries = rows(text)
    found = {cells[0] for cells in entries}
    missing = [name for name in IDS if name not in found]
    extra = sorted(found - set(IDS))
    if missing:
        issues.append(f"台账缺条目: {missing}")
    if extra:
        issues.append(f"台账多出未登记条目: {extra}")
    for cells in entries:
        name, location, blocking, domain, evidence, state = cells
        if not all((location, blocking, domain, evidence)):
            issues.append(f"{name} 缺承接位置／默认阻断／责任域／证据类型")
        if state != "待决 / GATE_PENDING":
            issues.append(f"{name} 状态被提级: {state}")
    for name in CONFLICTS:
        if name not in text:
            issues.append(f"D10 缺冲突类别: {name}")
    for phrase in FIRST_DELIVERABLES + DECISION_SCOPE:
        if phrase not in text:
            issues.append(f"缺写实口径: {phrase}")
    for token in FORBIDDEN:
        if token in text:
            issues.append(f"台账出现提级或硬编码实际值: {token}")
    if re.search(r"0 次候选升基线|0 次归属登记／计数／Deployment 改写", text) is None:
        issues.append("缺 0 次归属改写／候选升基线声明")
    print("门禁台账静态核对")
    print(f"  D10 冲突类别: {len(CONFLICTS)}")
    print(f"  台账条目: {len(entries)} / 期望 {len(IDS)}")
    print(f"  门禁首份交付物: {len(FIRST_DELIVERABLES)}")
    print(f"  全部状态: 待决 / GATE_PENDING")
    print(f"  violations: {len(issues)}")
    for issue in issues:
        print("  -", issue)
    return 1 if issues else 0


if __name__ == "__main__":
    sys.exit(main())
