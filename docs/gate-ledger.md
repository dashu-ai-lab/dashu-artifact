# 门禁冲突与待决／GATE_PENDING 台账（只读登记）

对应 `openspec/changes/archive/2026-12-30-dashu-artifact-dev/tasks.md` 8.2、设计 D10 六类冲突、[APA-08](<../../../openspec/changes/archive/2026-12-30-dashu-artifact-dev/specs/artifact-persistence-alignment/spec.md>) 与用户 2026-12-30「全部按你的建议处理」裁决。本页只登记承接位置、默认阻断行为、责任域与所需证据类型，**不提级、不勾选 Case、不代签、不升基线、不改归属登记／计数／Deployment 定义**。严格校验、隔离空库自洽与单测只作组件与材料证据。

状态一律为 `待决 / GATE_PENDING`；「默认阻断行为」是本变更代码层的失败关闭口径，不是放行条件。

## 1. D10 六类冲突登记

| 冲突类别 | 承接位置 | 默认阻断行为 | 责任域 | 所需证据类型 |
|---|---|---|---|---|
| 归属冲突 | 设计 D10 第 ③ 条、`docs/contract-baseline.md` §1、本页 §3 `ASDB-Q1` | 按开发线／签认线／登记线三线分离；不改 12 部署单元、13 库／7 工程标识、`SERVICES`／`SCHEMAS` 登记、归属登记与 Deployment 定义，不新增第 14 个已登记逻辑库 | 统一成果＋运维＋数据库负责人＋安全；`ASDB-G1` 裁决、`ASDB-G3` 上线放行前置 | 归属签认单（责任域联签） |
| 方案命名与目录冲突 | `docs/contract-baseline.md` §1、`scripts/check_schema_baseline.py` | 以现行 `./database/{库名}/schema.sql` 为唯一交付位置；不恢复 `dashu-ai-services` 旧名、不建第二套基线、不改历史入口 | 统一成果＋文档责任域（措辞订正另立 doc-only 变更） | 现行 SQL 口径与措辞订正变更 |
| 协议冲突 | `docs/contract-baseline.md` §2／§3、`internal/transport/shapes.go` | 未覆盖档位按 `400003`／`503003` 失败关闭；不自造字段／必填性／成功状态码／`Location` 格式／错误码／状态枚举；候选默认关闭、不新增公开路由；不指定裁定载体文件 | 分册／A0 台账责任域与身份联签责任域 | 「裁定来源与联签结论」 |
| 门禁冲突 | 本页 §2、`openspec/changes/archive/2026-12-30-dashu-artifact-dev/tasks.md` §8.2 | 保持 `待决 / GATE_PENDING`，不勾选 §9.2 Case、不启用候选、不把静态校验当放行 | 各门禁责任域 | 各条目所列责任域证据 |
| 历史证据冲突 | `scripts/check_contract_baseline.py` 输出、`docs/contract-baseline.md` §1 | A0 归档机器稿、34 组结构样本、旧 monorepo 路径只作离线静态基准；不改名归档材料、不伪造联验结论 | 归档与评审责任域 | 归档材料原件与静态对照统计 |
| 版本状态冲突 | `scripts/check_schema_baseline.py`、`internal/infrastructure/postgres/content.go` | `schema.sql` 仍标「评审稿，非冻结」；不冻结结构、不把候选阈值设为线上默认、不加 `ciphertext` 列或 `wrapped_key bytea`；`INLINE` 未获签认前失败关闭或仅隔离候选 | `ASDB-Q3`／F03／F04 与安全／运维评审 | `INLINE` 密文字节承载与 KMS 包封策略 |

## 2. 待决／GATE_PENDING 条目台账

表中「承接位置」为代码／文档内的登记位置，「状态」列所有条目保持 `待决 / GATE_PENDING`，无条目被提级或勾选。

| 编号 | 承接位置 | 默认阻断行为 | 责任域 | 所需证据类型 | 状态 |
|---|---|---|---|---|---|
| F01 | `internal/application/candidates.go` `GapDebug`；`docs/contract-baseline.md` §3 | DEBUG 档未覆盖形状失败关闭，候选默认 `false` | 分册／A0 台账责任域 | 私有线规联签与缺口裁定 | 待决 / GATE_PENDING |
| F02 | `internal/application/candidates.go` `GapLocal`；`docs/contract-baseline.md` §3 | LOCAL 档未覆盖形状失败关闭，候选默认 `false` | 分册／A0 台账责任域 | 私有线规联签与缺口裁定 | 待决 / GATE_PENDING |
| F03 | `internal/application/candidates.go` `GapMultiFile`；本页 §3 | 多文件档失败关闭；不由本域选 SDK／桶 | 安全／运维评审、统一成果 | `INLINE` 密文字节承载与 KMS 包封策略 | 待决 / GATE_PENDING |
| F04 | `internal/application/candidates.go` `GapObjectBranch`；本页 §3 | 受管对象分支候选默认 `false`，不设线上阈值 | 安全／运维评审、统一成果 | `INLINE` 密文字节承载与 KMS 包封策略 | 待决 / GATE_PENDING |
| F05 | `internal/application/candidates.go` `GapBackground`；D13 证据顺序 | 超出小文本 BACKGROUND 失败关闭，不合并档位线规 | 分册／A0 台账责任域 | 独立档位验收证据 | 待决 / GATE_PENDING |
| F06 | `internal/application/candidates.go` `GapReadContract`；`internal/application/content_access.go` | 流内复查预算未冻结时失败关闭，不静默放宽 | 安全／运维评审、Identity 联签 | 实际受众／绑定／期限签认 | 待决 / GATE_PENDING |
| F07 | `internal/application/candidates.go` `GapProfileShape`；`internal/transport/shapes.go` | 未定义形状失败关闭，不指定裁定载体文件 | 分册／A0 台账责任域 | 「裁定来源与联签结论」 | 待决 / GATE_PENDING |
| R1 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 归档责任域 | 责任域联签结论 | 待决 / GATE_PENDING |
| R2 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 归档责任域 | 责任域联签结论 | 待决 / GATE_PENDING |
| R3 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 归档责任域 | 责任域联签结论 | 待决 / GATE_PENDING |
| R4 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 归档责任域 | 责任域联签结论 | 待决 / GATE_PENDING |
| R5 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 归档责任域 | 责任域联签结论 | 待决 / GATE_PENDING |
| R6 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 归档责任域 | 责任域联签结论 | 待决 / GATE_PENDING |
| R7 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 归档责任域 | 责任域联签结论 | 待决 / GATE_PENDING |
| R8 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 归档责任域 | 责任域联签结论 | 待决 / GATE_PENDING |
| RA-G1 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 门禁责任域 | 门禁联签与验收矩阵签认 | 待决 / GATE_PENDING |
| RA-G2 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 门禁责任域 | 门禁联签与验收矩阵签认 | 待决 / GATE_PENDING |
| RA-G3 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 门禁责任域 | 门禁联签与验收矩阵签认 | 待决 / GATE_PENDING |
| RA-G4 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 门禁责任域 | 门禁联签与验收矩阵签认 | 待决 / GATE_PENDING |
| RA-G5 | `docs/contract-baseline.md` §3 | 未签认结果不作放行 | result-api 门禁责任域 | 门禁联签与验收矩阵签认 | 待决 / GATE_PENDING |
| ASDB-Q1 | 设计 D10 第 ③ 条；本页 §3 | 三线分离，不改归属登记／计数／Deployment | 统一成果＋运维＋数据库负责人＋安全 | 归属签认单 | 待决 / GATE_PENDING |
| ASDB-Q2 | `scripts/check_schema_baseline.py` | 17 表评审稿仍非冻结，不升基线 | 数据库负责人＋安全 | 结构冻结签认 | 待决 / GATE_PENDING |
| ASDB-Q3 | 本页 §3；`internal/infrastructure/postgres/content.go` | `INLINE` 未获签认前失败关闭或仅隔离候选 | `ASDB-Q3`／F03／F04 责任域 | `INLINE` 密文字节承载与 KMS 包封策略 | 待决 / GATE_PENDING |
| ASDB-Q4 | `scripts/check_lp_vectors.py` | LP 与 `commit_key` 向量待签，不自造键格式 | 统一成果＋数据库负责人 | 跨语言向量联签 | 待决 / GATE_PENDING |
| ASDB-Q5 | `scripts/check_schema_baseline.py` | 容量与 RPO／RTO 未测量，不设线上默认 | 运维＋安全 | 容量与 RPO／RTO 实测证据 | 待决 / GATE_PENDING |
| ASDB-G1 | 设计 D10 第 ③ 条；本页 §3 | 归属裁决不阻塞本变更开发，不代签 | 统一成果＋运维＋数据库负责人＋安全 | 归属签认单裁决 | 待决 / GATE_PENDING |
| ASDB-G2 | 本页 §1 归属冲突 | 正式升基线或改计数另立 doc-only 变更 | 登记线责任域 | doc-only 变更与登记对照 | 待决 / GATE_PENDING |
| ASDB-G3 | 设计 D10 第 ③ 条；本页 §3 | 上线放行前置不因代码交付解除 | 统一成果＋运维＋数据库负责人＋安全 | 上线放行联签 | 待决 / GATE_PENDING |
| Q3 | 设计 D10 第 ③ 条；本页 §1 | 措辞保持「送审口径，不是责任域签认」，不改 12 部署单元 | 签认线／登记线责任域 | 归属签认单与登记线变更 | 待决 / GATE_PENDING |
| Q6 | 设计 D10 第 ③ 条；本页 §1 | 措辞保持「送审口径，不是责任域签认」，不改 13 库归属映射 | 签认线／登记线责任域 | 归属签认单与登记线变更 | 待决 / GATE_PENDING |
| IDEM-02 | `internal/infrastructure/postgres/runtime_sql.go` | 幂等键保留期未冻结，哨兵 0 按未配置失败关闭 | 统一成果＋数据库负责人 | 保留期与防重策略签认 | 待决 / GATE_PENDING |
| REV-03 | `internal/application/visibility.go` | 不按时间挑 head，只经独立 head 决定 CAS | 任务中心治理责任域 | 权限修订与 head 决定签认 | 待决 / GATE_PENDING |
| P0-BG | 设计 D13、本页 §4 | 先验顺序只限定证据准备，不是门禁提级或 Case 勾选 | `P0-BG` 验收责任域 | `A0 → A1 → A4 小文本 + A6 最小读回` 证据 | 待决 / GATE_PENDING |
| REL-05 | 设计 D13、本页 §4 | 保持 `GATE_PENDING`，不勾选适用 Case | 发布责任域 | 独立档位验收证据 | 待决 / GATE_PENDING |
| REL-06 | 本页 §1 版本状态冲突 | 候选阈值不设线上默认、不启用候选升基线 | 运维＋安全 | 阈值冻结与压测签认 | 待决 / GATE_PENDING |
| REL-11/12 | 设计 D10 第 11／12 条、本页 §3 | 只定实现口径，不裁定对象 SDK／桶与受众／动作实际值 | F03／F04／F06 与安全／运维评审、Identity 联签 | 待签发占位配置与联签首份交付物 | 待决 / GATE_PENDING |
| §9.2 验收矩阵（14 行） | 设计 D10 门禁冲突、本页 §2 | 不勾选 Case、不把静态校验或隔离自洽当放行 | 全产品上线门禁责任域 | 真实三分支联验与 14 行矩阵签认 | 待决 / GATE_PENDING |

## 3. 三项门禁首份交付物（写实，不指定载体）

1. `ASDB-Q1`：**统一成果＋运维＋数据库负责人＋安全的归属签认单**（Schema 名 `artifact`／建议库名 `dashu_artifact`、升基线条件、是否及何时进入 13 库归属映射与 `REVIEW_ZONES`）；由 `ASDB-G1` 承接裁决、`ASDB-G3` 作为上线放行前置，不阻塞本变更开发。承接位置：设计 D10 第 ③ 条与本页 §1 归属冲突；责任域：统一成果＋运维＋数据库负责人＋安全；证据类型：责任域联签的归属签认单；状态 `待决 / GATE_PENDING`。
2. `ASDB-Q3`／F03／F04：**`INLINE` 密文字节承载与 KMS 包封策略**。承接位置：本页 §1 版本状态冲突与 §2 对应条目、`internal/infrastructure/postgres/content.go`；默认阻断：未获签认前 `INLINE` 失败关闭或仅隔离候选开启，不加 `ciphertext` 列或 `wrapped_key bytea`；责任域：F03／F04／`ASDB-Q3` 与安全／运维评审；证据类型：承载与包封策略签认；状态 `待决 / GATE_PENDING`。
3. **未定义形状的裁定来源与联签结论**：由责任域决定分册补章／A0 台账升级／新正式 OpenAPI 稿，本变更不指定载体文件。承接位置：本页 §1 协议冲突、`docs/contract-baseline.md` §3；默认阻断：未联签不启用候选、未覆盖档位失败关闭、不自造形状；责任域：分册／A0 台账责任域与身份联签责任域；证据类型：裁定来源说明与联签结论；状态 `待决 / GATE_PENDING`。

**第 11 条实现口径（版本状态冲突）：** 65,536 字节清单上限按已确认取舍实现；1 MiB／8 MiB／100 项／512 MiB、媒体类型与扫描、供应方／镜像／SDK／桶／KMS、RPO／RTO、并发与 p95 均不设线上默认；候选开关默认 `false`，隔离测试不擅自选定 SDK／桶，交 F03／F04／F06 与安全／运维评审。

**第 12 条实现口径（协议冲突）：** 不裁定对象 SDK／桶与受众／动作实际值、只放待签发占位配置；`default: DENY` 的本地操作表不硬编码候选动作与实际受众；实际受众／绑定／期限与签认由 Identity 联签责任域提供首份交付物、不接正式流量。两条只定实现口径、不代责任域拍板，仍归入既有六类冲突，不新增第七类、不改 14 项正式目录。

## 4. 证据顺序与不提级声明

按 D13：先 `A0 → A1 → A4 小文本 + A6 最小读回` 收敛 `P0-BG`／`REL-05`，`A2` W1 小 JSON 并行准备、`A3` 不阻塞；各档独立验收，不勾选适用 Case。实现按 8 组依赖顺序推进，开发顺序与验收／证据顺序相互独立。

本变更 0 次归属登记／计数／Deployment 改写、0 次候选升基线、0 次把评审稿标为冻结基线、0 次把增量规格并入 `openspec/specs/`；`schema.sql` 仍标「评审稿，非冻结」。隔离空库自洽、静态校验、`go test` 与 `openspec validate --strict` 只作材料与组件证据，不宣称责任域联签、结构冻结、契约冻结、真实三分支联验或生产放行；归档不关闭门禁。
