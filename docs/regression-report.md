# 全量回归与证据等级台账（8.4）

对应 `openspec/changes/archive/2026-12-30-dashu-artifact-dev/tasks.md` 8.4、AHA-08 与 D11。所有命令在 `dashu-artifact/` 根目录原样执行，输出可复验；本页只记录组件与材料证据，不宣称责任域联签、结构冻结、契约冻结、真实三分支联验或生产放行。

## 1. 四项检查与静态脚本结果

| 检查 | 结果 | 可复验统计 |
|---|---|---|
| `gofmt -l ./cmd ./internal` | 通过 | 无输出 |
| `go build ./...` | 通过 | 无输出 |
| `go test ./... -count=1` | 通过 | 7 个含测试包 `ok`，其余包标注 `no test files` |
| `go vet ./...` | 通过 | 无输出 |
| `go test -race ./... -count=1` | 通过 | 7 个含测试包 `ok` |
| `python3 scripts/check_go_quality.py` | 通过 | 74 文件／12,972 行／672 条有效注释（中文 672，比例 1.000）／551 函数／最长函数 78 行／最长行 120 列／违规 0 |
| `python3 scripts/check_contract_baseline.py` | 通过 | 只读来源 9 份，契约改写 0；14 项目录／13 处未单列响应约定／3 个私有候选；评审稿冻结基线标记 0 次 |
| `python3 scripts/check_schema_baseline.py` | 通过 | 17 表／242 字段行上中文注释／166 命名约束／16 显式索引；DDL 正文改写 0 次 |
| `python3 scripts/check_lp_vectors.py` | 通过 | 跨语言向量 7 项，固定常量 7 项，违规 0 项 |
| `python3 scripts/check_gate_ledger.py` | 通过 | D10 六类冲突／37 条待决 `GATE_PENDING` 条目／3 项门禁首份交付物，违规 0 |
| `./scripts/run_pg_fixture.sh` | 通过 | 隔离空库正反例逐例回滚；内容分支端到端例随一次性临时实例销毁 |

表驱动 `t.Run` 统计：`func Test` 112 个、`t.Run(` 113 处，覆盖主路径、失败、边界、权限、幂等、并发与撤权；`go test -race` 复核并发同键创建与同父续改分支。

## 2. 覆盖矩阵（表驱动 `t.Run` 代表例）

| 类别 | 代表用例 | 断言口径 |
|---|---|---|
| 主路径 | `TestPartReadOnlyVerifiedCarriesFacts`、`TestOperationAccept`、`TestVisibilityList`、`TestContentRoutes` | 只有 `VERIFIED` 带实际长度／摘要；`202` 无证明；默认 `limit 50`；全文 `200` |
| 失败 | `TestPartUploadWriteDecision`、`TestFinalCommit`、`TestEvidenceLookup` | 超时／`404001` 不再物理写；回滚不报告 `SUCCEEDED`；权威故障按已登记码分流 |
| 边界 | `TestPartUploadBodyShape`、`TestVisibilityList`、`TestContentOpen` | `Content-Length`／`Content-Digest`／固定段计划；`limit` 上限 100；多段与越界 Range 不泄露大小 |
| 权限 | `TestFactRoute`、`TestCandidateEnabledStillAuthorizesEachAction`、`TestVisibilityExactVersionAndHead` | 阶段证据跨阶段复用 `403001`；候选显式开启仍逐动作验权；越界不披露存在性 |
| 幂等 | `TestConcurrentReserveSameKey`、`TestFinalReadOriginalKey`、`TestTicketIssue` | 同键只一批次／一预占／一回执；只按原键查证；同参重放回原回执且每次验权 |
| 并发 | `TestConcurrentReserveSameKey`、`TestConcurrentContinuationBranches` | 20／8 路并发同键或同父分支，`go test -race` 复核 |
| 撤权 | `TestSourceGateBlocksAllEntries`、`TestContentStreamRecheck`、`TestCancelDoesNotRewriteCommitted` | 七类读侧入口全阻断；复查边界停发并如实记录已交付量；取消不改写 `COMMITTED` |

## 3. 证据等级标注

- 上述单测、静态检查、隔离空库自洽与 `openspec validate --strict`：**模拟／真实组件证据**（Go 组件与静态材料级），不作放行证据。
- `run_isolation_integration.sh` 在缺外部授权／真实网关证据／权威环境时把联调链登记为 `NOT_RUN` 并列出 12 项阻塞条件，证据等级为「模拟／真实组件（静态与单测证据，非隔离端到端）」，联调链已完成步骤 0／9；**未取得隔离端到端证据**。
- 真实组件／隔离端到端／正式验收对应的实际受众、绑定、私有线规、对象与密钥策略及 §9.2 验收矩阵，仍按 `docs/gate-ledger.md` 保持 `待决 / GATE_PENDING`，不勾选适用 Case、不启用候选升基线。
