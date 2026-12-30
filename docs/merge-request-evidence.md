# 合并请求证据台账（8.5）

对应 `openspec/changes/archive/2026-12-30-dashu-artifact-dev/tasks.md` 8.5。只汇总变更 ID、规格链接、校验输出与测试证据；未完成或受阻的适用 Case 保持未勾选，不作放行声明。

## 1. 变更与制品

- 变更 ID：`dashu-artifact-dev`；Schema：`spec-driven`；归档位置：`openspec/changes/archive/2026-12-30-dashu-artifact-dev`。
- `openspec status --change dashu-artifact-dev`：`Progress: 4/4 artifacts complete`，`[x] proposal`／`[x] specs`／`[x] design`／`[x] tasks`，`All planning artifacts complete!`。
- `openspec validate dashu-artifact-dev --strict`：`Change 'dashu-artifact-dev' is valid`。
- `openspec instructions apply --change "dashu-artifact-dev" --json`（8.5 勾选后复核）：`state=all_done`，`progress={'total': 34, 'complete': 34, 'remaining': 0}`；上述 status／validate 输出为归档前观察值。
- 归档后 `openspec list --json` 的活跃变更列表为空；按用户选择的 `Sync now`，6 份增量规格已同步到 `openspec/specs/` 对应主规格，`openspec validate --specs` 为 25 passed / 0 failed。

## 2. 六个能力增量规格链接

| 能力 | 规格链接 | `### Requirement:` 数 |
|---|---|---|
| 提交事务 | `openspec/changes/archive/2026-12-30-dashu-artifact-dev/specs/artifact-commit-transaction/spec.md` | 8 |
| 内容访问 | `openspec/changes/archive/2026-12-30-dashu-artifact-dev/specs/artifact-content-access/spec.md` | 6 |
| 宿主装配 | `openspec/changes/archive/2026-12-30-dashu-artifact-dev/specs/artifact-host-assembly/spec.md` | 9 |
| 持久对齐 | `openspec/changes/archive/2026-12-30-dashu-artifact-dev/specs/artifact-persistence-alignment/spec.md` | 8 |
| 提交 API | `openspec/changes/archive/2026-12-30-dashu-artifact-dev/specs/artifact-submission-api/spec.md` | 8 |
| 可见性 API | `openspec/changes/archive/2026-12-30-dashu-artifact-dev/specs/artifact-visibility-api/spec.md` | 8 |

上表为归档目录内保留的 delta 规格；归档时按用户选择的 `Sync now` 已同步生成 `openspec/specs/` 下 6 份同名主规格，各主规格含相同数量需求，未在同步中改写需求内容。

## 3. 目录、候选与冲突登记

- 14 项正式目录：见 `docs/contract-baseline.md` §2.1；默认清点在 `internal/transport/candidate_http_test.go` 的 `TestDefaultCatalogRoutes` 复核，3 个默认关闭私有候选与控制面 `/api/v2` 路径均返回 `404001`。
- 3 个私有候选：`closeArtifactOriginalWrite`、`acquireArtifactAcceptanceHold`、`getArtifactAcceptanceHold`；仅在 `CatalogOptions.CandidateEnable=true` 时解析，仍逐动作验权。
- D10 六类冲突：归属冲突、方案命名与目录冲突、协议冲突、门禁冲突、历史证据冲突、版本状态冲突，登记于 `docs/gate-ledger.md` §1。
- 门禁移交状态：`docs/gate-ledger.md` §2 的 37 条全部 `待决 / GATE_PENDING`，含三项门禁首份交付物；`scripts/check_gate_ledger.py` 输出 `台账条目: 37 / 期望 37`、`全部状态: 待决 / GATE_PENDING`、`violations: 0`。

## 4. 校验输出与测试证据台账

| 证据 | 位置／命令 | 结果 |
|---|---|---|
| 四项检查 | `go test ./... -count=1`、`go vet ./...`、`go test -race ./... -count=1`、`scripts/check_go_quality.py` | 全通过；统计见 `docs/regression-report.md` §1 |
| 静态脚本组 | `check_contract_baseline.py`／`check_schema_baseline.py`／`check_lp_vectors.py`／`check_gate_ledger.py` | 全通过，违规 0 |
| 隔离空库夹具 | `./scripts/run_pg_fixture.sh` | 通过；不执行正式初始化／回填／角色重授 |
| 隔离联调入口 | `./scripts/run_isolation_integration.sh` | 静态与组件检查 9 项 `STATIC PASS`；联调链 0／9 步，12 项外部权威条件阻塞已精确登记 |
| 覆盖矩阵 | `docs/regression-report.md` §2 | 主路径／失败／边界／权限／幂等／并发／撤权七类表驱动 `t.Run` 代表例 |
| 证据等级 | `docs/regression-report.md` §3 | 模拟／真实组件；未取得隔离端到端或正式验收证据 |

## 5. 未完成或受阻的适用 Case（保持未勾选）

- 缺外部授权、真实网关证据、设备证明与权威环境：隔离联调链未执行，阻塞条件与已完成步骤登记于 `.tmp-isolation-integration/report.txt`，不伪造成功、不以跨域直写业务表或固定成功响应补齐。
- 方案 §9.2 的 14 行验收矩阵、`F01`–`F07`、`R1`–`R8`／`RA-G1`–`RA-G5`、`ASDB-Q1`–`Q5`／`ASDB-G1`–`G3`、`Q3`／`Q6`、`IDEM-02`／`REV-03`、`P0-BG`／`REL-05`／`REL-06`／`REL-11/12`：全部保持 `待决 / GATE_PENDING`，无条目被提级或勾选。
- `ASDB-Q1` 归属签认单、`ASDB-Q3`／F03／F04 的 `INLINE` 承载与 KMS 包封策略、「裁定来源与联签结论」三项门禁首份交付物状态不变；`schema.sql` 仍标「评审稿，非冻结」，0 次归属登记／计数／Deployment 改写、0 次候选升基线。
