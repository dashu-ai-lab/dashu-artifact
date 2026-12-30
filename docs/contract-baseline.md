# 可证形状清单／缺口清单（静态基线，只读核对）

本页是 `dashu-artifact` 实现的静态基线核对材料，对应 `openspec/changes/archive/2026-12-30-dashu-artifact-dev/tasks.md` 1.1、设计 D1（可证形状边界）、D10（六类冲突登记）与 D13（验收优先顺序与档位判定口径）。**只读**：不改写任何正式方案、分册、归档机器稿或 `schema.sql`；A0 归档机器稿 `x-contract-status: JOINT_REVIEW_REQUIRED`／`x-default-enabled: false` 不作冻结基线，不据此推断实施准入。实现只取四类可证来源，未决形状集中在 `transport` 窄映射层并附静态对照。

## 1. 四类可证来源

| 来源 | 用途 | 边界 |
|---|---|---|
| 成果 API 分册正式版 V1.0 §接口目录（19–32 行）与 1–207 的 W1 单根 JSON（54–84 行）、BACKGROUND 小文本（96–123 行）报文表 | 14 项方法／路径／状态语义、W1 与 BACKGROUND 各自可证字段／状态／错误分类 | 208–708 逐接口节共 13 处声明「未单列响应约定」，示例统一 `Host: example.invalid` 的旧布局；不据此推断正式响应或必填字段 |
| A0 覆盖台账 `api.md` 的 14 项正式操作＋3 个默认关闭私有候选、A0 08–14 投影 | 08–14 已知请求及响应投影、核心拒绝和缺口、私有候选清单 | 归档机器稿只作送审投影与离线静态基准；「有机器形状的部分／仍缺联签项」明确 wire 契约不齐 |
| 领域服务 API 公共约定正式版 V1.0 与 05 平台统一错误码规范 V1.2、03 接口与事件设计规范 V1.3 | `code/message/data` 三字段信封、六位码、公共响应头、405 无正文 + `Allow`、真实 HTTP 状态 | 协议例外未冻结部分只登记，不自编错误码或额外字段 |
| 分册接口目录的方法／路径／状态语义 | 路由注册与统一锁序之外的目录级事实 | 逻辑领域分面不代表独立进程或域名；控制面 19–21 公开投影与 121 项基线不变 |

运行时字段、约束名与注释正文唯一以 `dashu-artifact/database/artifact/schema.sql`（4 组 17 张表、评审稿非冻结）为准；方案 §7.1 的 18 行＋3 行逻辑契约逐行核对到 17 表，只作「必须保存的事实清单」，不按行建表。

## 2. 可证形状清单

### 2.1 14 项正式目录（方法与路径严格按分册接口目录）

| # | 方法与路径 | 可证成功语义 |
|---|---|---|
| 01 | `POST /internal/v1/artifact-submissions` | `201` + `Location` 指向原批次；`Idempotency-Key=submission_key`；Body 上限 65,536 字节 |
| 02 | `GET /internal/v1/artifact-submissions/{submission_id}` | `200 Submission`；原批次只读 |
| 03 | `PUT /internal/v1/artifact-uploads/{upload_id}/parts/{part_no}` | `200` 仅 `VERIFIED` 带实际长度／摘要；`application/octet-stream`、`Content-Length`、`Content-Digest` |
| 04 | `GET /internal/v1/artifact-uploads/{upload_id}/parts/{part_no}` | `200` 四条段态；W1 非 `VERIFIED` 回期望长度／摘要，BG 为 `null` |
| 05 | `POST /internal/v1/artifact-submissions/{submission_id}/commitments` | `202` + `Location` 指向 `operation_id`；`Idempotency-Key=commit_key`；仅受理 |
| 06 | `GET /internal/v1/artifact-operations/{operation_id}` | `200` 五条操作状态；仅 `SUCCEEDED` 附 `proof`、仅 `FAILED` 附 `failure_code` |
| 07 | `GET /internal/v1/artifact-commitments` | `200` `FACT` 原事实／`ACCEPTANCE` 独立完整性证据；原六坐标 + `evidence_use` |
| 08 | `GET /internal/v1/tasks/{task_id}/artifacts` | `200 {items:[Artifact],next_cursor}`；`limit` 默认 50／上限 100 |
| 09 | `GET /internal/v1/artifacts/{artifact_id}/versions/{version_id}` | `200` 确切不可变版本元数据 |
| 10 | `GET /internal/v1/artifacts/{artifact_id}` | `200` 当前明确获准 head 元数据 |
| 11 | `POST /internal/v1/artifacts/{artifact_id}/head-decisions` | `200` 原决定回执；首次 `expected_head_ref` 明确 null、CAS |
| 12 | `POST /internal/v1/artifacts/{artifact_id}/access-tickets` | `200 {url,expires_at,artifact}`；唯一 `READ|DOWNLOAD` 动作 |
| 13 | `GET /api/v1/artifact-access/{ticket_id}/content` | 逐次验权后全文 `200`／单范围 `206`；强 ETag、实际长度 |
| 14 | `HEAD /api/v1/artifact-access/{ticket_id}/content` | 与 GET 同一套验权、无正文的已知 `200` 元数据 |

失败一律三字段信封 + 已登记六位码 + `data:null` + 真实 HTTP 状态；405 是协议层例外（无正文 + `Allow` + `X-Request-ID` + `Cache-Control: no-store`）。本变更可引用的已登记码：`400001`–`400003`、`401001`／`401002`、`403001`、`404001`、`409001`／`409002`、`429001`／`429002`、`500001`、`502001`、`503001`–`503004`、`504001`；05 规范含更多编号，但**不得自造**字段、必填性、成功状态码、`Location` 格式、错误码或状态枚举。

### 2.2 三条状态轴与摘要

`RESERVED/RECEIVING/VERIFYING/COMMITTED/QUARANTINED/RECOVERY_REQUIRED`（批次）、`PENDING/INTENT/VERIFIED/UNKNOWN`（段）、`ACCEPTED/VERIFYING/SUCCEEDED/FAILED/RECOVERY_REQUIRED`（操作）各自演化；摘要统一 `sha256:` + 64 位小写十六进制（71 字符），`submission_key`／`commit_key` 按 LP(x) 与原提交键固定域分隔派生，`manifest_digest`／`request_digest`／`content_digest` 各司其职；`Idempotency-Key` 为 16–128 ASCII 原键，段 PUT 以路径＋锁定清单绑定原键。

### 2.3 档位与私有候选

- 档位由**可信服务身份与任务中心原始 claim** 判定；`source_kind` 只作原六坐标比对、不以请求体或自报身份头选档。W1／BACKGROUND／LOCAL／多文件／通用档**线规相互独立**，只用该档已定义形状、不跨档外推 `write_closure`／期望长度／`null`／`evidence_use`；阶段证据不跨阶段或跨档复用。A0 台账与两份分支评审 OpenAPI 仅作送审投影。
- 3 个默认关闭私有候选：`closeArtifactOriginalWrite`（`POST /internal/v1/artifact-write-closures`）、`acquireArtifactAcceptanceHold`（`PUT /internal/v1/artifact-acceptance-holds/{acceptance_id}`）、`getArtifactAcceptanceHold`（`GET` 同路径）；默认 `404001`，不计 14 项目录。
- A14 `GET /internal/v1/artifact-acceptance-decisions/{acceptance_id}` 属**任务中心权威**，不是本服务第 4 个候选，不由本服务实现或注册。
- 验收与证据准备顺序按 D13：`A0 → A1 → A4 小文本 + A6 最小读回` 先收敛 `P0-BG`／`REL-05`，`A2` W1 小 JSON 并行准备、`A3` 不阻塞；实现仍按 8 组依赖顺序，各档独立验收，不勾选 §9.2 Case、不提级 `GATE_PENDING`。

## 3. 缺口清单（未覆盖档位显式失败关闭并登记）

| 缺口 | 可证边界 | 默认阻断与承接 |
|---|---|---|
| 分册 208–708 未单列响应约定（13 处） | 逐接口节明确「权威线规状态：见页首 OpenSpec 覆盖台账」「下表不补造缺失线规」 | 只用 1–207／A0 投影／公共约定／目录可证形状；缺形状按 `400003`／`503003` 等已登记码失败关闭，「裁定来源与联签结论」列门禁首份交付物 |
| 通用／LOCAL／多文件／DEBUG／BACKGROUND 超出小文本 | A0 台账第 32 行与「七项 A0 缺口的送审清单」明确无完整入站报文 | 档位显式失败关闭；交 F01／F02／F04／F07 与责任域联签，不合并成一份线规契约 |
| W1 `manifest_schema_version` | A0 台账标 `unresolved-fixture-only`、BG 的值 `1` 不得借用 | 不配默认值、不自动协商、未知值拒绝，交 F02 |
| 条件头／`416`／HEAD-Range／`304`／传输体超限 | 405 是唯一已决例外 | 按已登记协议例外与三字段信封处理并登记待联签差异，不新增六位码、不改写 HTTP 状态 |
| 票据 TTL、流内撤权复查预算、防重期 | ≤5 分钟／每 ≤1 MiB 或 ≤2 秒／至少 7 天均为候选 | 不设线上默认，按失败关闭或隔离候选配置，交 F05／F06／`IDEM-02`／`ASDB-Q5` |
| 容量、对象、密钥与扫描策略（第 11 条） | 65,536 字节清单上限按已确认取舍；1 MiB／8 MiB／100 项／512 MiB、供应方／SDK／桶／KMS、RPO≤5min／RTO≤60min 均候选且未测量 | 阈值不设线上默认、`EnableObjectBranch` 等开关默认 `false`、隔离测试不擅自选 SDK／桶；交 F03／F04／F06 与安全／运维评审 |
| 受众／动作实际值（第 12 条） | `artifact.write`／`artifact.background.write` 等为候选授权档且「实际登记值待 Identity 联签」 | `default: DENY` 本地操作表只放待签发占位配置，缺受众／白名单／证书拒绝启动，不接正式流量；首份交付物由 Identity 联签责任域提供 |
| `INLINE` 密文字节承载 | 评审稿只有 `key_ref`／`envelope_ref`／`cipher_digest`／`storage_locator_ref`／`wrapped_key_ref` 等可核对事实与稳定引用 | 未获 `ASDB-Q3`／F03／F04 签认前失败关闭或仅隔离候选开启；不加 `ciphertext`／`wrapped_key bytea` 列、不改 DDL |

## 4. 六类冲突登记（D10，不静默改写）

| 类别 | 登记内容 | 默认阻断 |
|---|---|---|
| 归属冲突 | `artifact` 库按 `Q3`／`Q6` 为送审口径；`ASDB-Q1` 首份交付物为归属签认单 | 三线分离，不改归属登记、不新增第 14 个逻辑库或 Deployment、不代签 |
| 方案命名与目录冲突 | §2.2／§7.1 历史入口、`§4.1` 小对象 `BYTEA`、§7.1 `wrapped_key bytea` 措辞 | 以 `./database/{库名}/schema.sql` 为唯一现行口径，只登记差异、措辞订正另立 doc-only 变更 |
| 协议冲突 | 14 项「✅ 通过」只代表目录级评审；3 个私有候选与 A14 归属；未冻结 HTTP 例外 | 可证形状边界＋失败关闭，不自造字段／错误码、不指定载体文件 |
| 门禁冲突 | F01–F07、`R1`–`R8`／`RA-G1`–`RA-G5`、`ASDB-Q*`／`G*`、`IDEM-02`／`REV-03`、`P0-BG`／`REL-05`／`REL-06`／`REL-11/12`、§9.2 矩阵 | 保持 `GATE_PENDING`，不勾选 Case、不把严格校验当放行 |
| 历史证据冲突 | A0 归档机器稿 34 组结构样本、W1 候选、旧 monorepo 路径、评审稿 SQL | 只作离线静态基准与结构自洽证据，不改名归档材料、不伪造联验结论 |
| 版本状态冲突 | `schema.sql` 仍标「评审稿，非冻结」；容量、RPO／RTO、承载位置未冻结 | 不冻结结构、不设候选阈值线上默认、不加列 |

第 1–5 条与第 ⑥⑦ 条用户裁决已定案；第 6／8／9 条按 D1 可证边界执行，第 7／10／13–16 条按当前登记口径执行。第 11／12 条只定实现口径、不裁定责任域取值，仍归入既有六类，不新增第七类。

## 5. 门禁首份交付物（本变更不代签）

1. `ASDB-Q1`：统一成果＋运维＋数据库负责人＋安全的归属签认单（Schema 名／建议库名／升基线条件／是否及何时进 13 库归属映射与 `REVIEW_ZONES`），由 `ASDB-G1` 承接、`ASDB-G3` 作放行前置。
2. `ASDB-Q3`／F03／F04：`INLINE` 密文字节承载位置与 KMS 包封策略；确认前 `INLINE` 失败关闭或仅隔离候选开启。
3. 未定义形状的「裁定来源与联签结论」：由责任域决定分册补章／A0 台账升级／新正式 OpenAPI 稿，本变更不指定载体。

## 6. 历史失效路径（精确登记，不改归档材料）

A0 台账与分册页首引用的 `../../../../01-现行技术方案/`、`../../../../03-接口与协议/`、`dashu-ai-services/task/dashu-task/openapi.task-coordination-v1-review.yaml`、`dashu-ai-document/openspec/...` 在现行目录（`01-技术方案/`、`03-接口协议/`、顶层 `dashu-*`）下不解析。按第 15 条口径只作只读静态基准，失效引用不改变本清单的可证来源；措辞订正另立 doc-only 变更。

## 7. 复验方式

在 `dashu-artifact` 目录执行 `python3 scripts/check_contract_baseline.py`，脚本按下方 SHA-256 基线核对 9 份只读权威文件是否被改写，并静态复核目录计数、免责声明计数、私有候选、评审稿状态字段、17 表结构与已登记错误码；输出「契约文件改写 0 次」「评审稿冻结基线标记 0 次」「合并档位线规 0 次」等统计，任一不符即非 0 退出。严格校验与静态自洽只作材料与组件证据，不宣称责任域联签、结构冻结或生产放行。

### 只读来源 SHA-256 基线（相对工作区根）

| 路径 | sha256 |
|---|---|
| `dashu-document/03-接口协议/02-服务 API 分册/大树统一成果服务 API 接口详细设计-正式版-V1.0.md` | `932da1c319a0ed8f64e105a5a10a9b0706b487f0707c7fa7b1ef5687a8b91487` |
| `dashu-document/03-接口协议/02-服务 API 分册/大树领域服务 API 公共约定-正式版-V1.0.md` | `dc4369cf614f0790b274ca3f88d3e7609f554d012a199d9bf5e124697732eabd` |
| `dashu-document/03-接口协议/04-索引与台账/接口评审状态清单.md` | `2e2956905c4d18313f68082b8008abd2b1a0933570c12a2484372cb38d132a21` |
| `dashu-document/02-约束规范/05 - 平台统一错误码规范 V1.2.md` | `702a04cee2b87618ba5a83b3de38beca39265df6d49334a6cad47f75e802cd78` |
| `dashu-document/03-接口协议/02-服务 API 分册/openapi.worker-background-artifact-v1-review.yaml` | `8d509c5ac7c10f6a0264d6b93e33b1f9a514a5aa99a80be11378e0e309a587fe` |
| `openspec/changes/archive/2026-12-27-workflow-engine-api/openapi.artifact-workflow-w1-review.yaml` | `b9844883d49c4b383b8829b758a890eb38b998716d61d41284de364d62977bcc` |
| `openspec/changes/archive/2026-12-28-implement-unified-artifact-service/api.md` | `6f41e82030789b3ed5e04c06d11893eb6c24ffc3717844cfbd332655c1bd895e` |
| `openspec/changes/archive/2026-12-28-implement-unified-artifact-service/artifact-service.openapi.draft.yaml` | `22b74b3dddb9a458206afdf9354eda4273519eea15d462626a1a7bcd68331193` |
| `dashu-artifact/database/artifact/schema.sql` | `d417f4b9df41eb2078b1ba90c050c3e55a04762af6e723030436ab74736f5f78` |
