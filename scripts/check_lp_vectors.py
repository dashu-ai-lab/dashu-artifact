#!/usr/bin/env python3
"""LP(x) 与键／摘要派生的跨语言向量复验（成果技术方案 V1.0 §3.2）。

用 Python 独立实现 4 字节大端长度前缀、SHA-256 与原键／三类摘要派生，
并与 Go 侧 internal/domain/lp_test.go 内联的同一批常量逐一比对。
只作组件向量证据；编码、commit_key 派生与向量仍待 ASDB-Q4 联签。
"""

from __future__ import annotations

import hashlib
import struct
import sys

PREFIX = "sha256:"
KEY_DOMAIN = "artifact-submit-v1"
KEY_PREFIX = "artifact-submit-v1-"
COMMIT_PREFIX = "artifact-commit-v1-"


def lp(parts: list[str]) -> bytes:
    """每个分量先写 4 字节无符号大端字节长度，再写原 UTF-8 字节。"""
    out = bytearray()
    for part in parts:
        raw = part.encode("utf-8")
        out += struct.pack(">I", len(raw))
        out += raw
    return bytes(out)


def digest(parts: list[str]) -> str:
    return PREFIX + hashlib.sha256(lp(parts)).hexdigest()


def coordinates() -> list[str]:
    return ["tenant-a", "env-a", "WORKFLOW", "RELEASE", "task-a", "attempt-a",
            "run-a", "1"]


def submission_key() -> str:
    return KEY_PREFIX + digest([KEY_DOMAIN, *coordinates()])[len(PREFIX):]


def commit_key(key: str) -> str:
    """W1 待签候选：前缀加原提交键 UTF-8 字节 SHA-256 的小写十六进制。"""
    return COMMIT_PREFIX + hashlib.sha256(key.encode("utf-8")).hexdigest()


def manifest_digest() -> str:
    parts = ["policy-v1", *coordinates(), "1", "root.json", "application/json", "8",
             PREFIX + "a" * 64, "ROOT_RESULT", "0", "1", "1", "8",
             PREFIX + "a" * 64]
    return digest(parts)


def request_digest(key: str, manifest: str) -> str:
    return digest([KEY_DOMAIN, "/internal/v1/artifact-submissions", key, manifest,
                   "config-ref", "policy-ref", "project-ref", '{"items":[{"slot":1}]}'])


def content_digest() -> str:
    return PREFIX + hashlib.sha256(b"01234567").hexdigest()


def vectors() -> dict[str, str]:
    key = submission_key()
    return {
        "lp_head_ab": lp(["ab"]).hex(),
        "lp_ambiguous": lp(["a:b"]).hex(),
        "submission_key": key,
        "commit_key": commit_key(key),
        "manifest_digest": manifest_digest(),
        "request_digest": request_digest(key, manifest_digest()),
        "content_digest": content_digest(),
    }


# Go 侧 internal/domain/lp_test.go 使用同一批常量；两侧任一漂移都会被各自断言发现。
EXPECTED = {
    "lp_head_ab": "000000026162",
    "lp_ambiguous": "00000003613a62",
    "submission_key": "artifact-submit-v1-f45540064645f5e5d1697733609c86e1b4bc5b313d3306363fb1b5901adf180a",
    "commit_key": "artifact-commit-v1-8c79d725a1c7d0b042692409d283ccaeeeae520218698e553a92553abf03b7ee",
    "manifest_digest": "sha256:75c5bde71582d4ef42b1a87fd57b37825cfb7b6953d1d277d7e6b2d042a64781",
    "request_digest": "sha256:3248fe1f8d2abafbe8f30b69d07668d1b694cbac95ccab0396dfc9a2df803843",
    "content_digest": "sha256:924592b9b103f14f833faafb67f480691f01988aa457c0061769f58cd47311bc",
}


def main() -> int:
    result = vectors()
    for name, value in result.items():
        print(f"{name}={value}")
    issues: list[str] = []
    for name, value in EXPECTED.items():
        if result.get(name) != value:
            issues.append(f"{name}: Python 侧向量与固定常量不一致")
    for name in ("submission_key", "commit_key", "manifest_digest", "request_digest",
                 "content_digest"):
        value = result[name]
        if name.endswith("_key"):
            if not value.startswith((KEY_PREFIX, COMMIT_PREFIX)) or not 16 <= len(value) <= 128:
                issues.append(f"{name}: 原键长度或前缀不成立")
        elif not value.startswith(PREFIX) or len(value) != 71:
            issues.append(f"{name}: 摘要格式不是 71 字符")
    print(f"跨语言向量 {len(result)} 项，固定常量 {len(EXPECTED)} 项，违规 {len(issues)} 项")
    for issue in issues:
        print("  -", issue)
    return 1 if issues else 0


if __name__ == "__main__":
    sys.exit(main())
