# dashu-artifact（统一成果服务宿主）

工程标识 `dashu-artifact`；运行时持久层唯一目标是 `database/artifact/schema.sql`（17 张表／评审稿，非冻结）。本工程对应已归档变更 `openspec/changes/archive/2026-12-30-dashu-artifact-dev`：14 项正式目录、3 个默认关闭私有候选、控制面 `/api/v2` 与 121 项公开基线的边界见 `docs/contract-baseline.md` 与设计 D1／D10／D13。

## 目录

```
cmd/artifact-service/        唯一组合根、配置与单一监听
internal/domain/            可信作用域、状态轴、摘要与具名常量
internal/application/       用例与事务边界、窄端口
internal/transport/         HTTP 编解码与分发（不直操作数据库）
internal/infrastructure/    外部依赖分面与适配器（不判断业务权限）
database/artifact/          评审稿 SQL，只读对齐
docs/contract-baseline.md   可证形状清单／缺口清单
scripts/                    静态基线与 Go 质量复核
```

## 隔离运行前提

- 只在隔离环境运行；不连接生产／非生产正式库，不执行正式空库初始化、回填或角色重授，不改 `schema.sql` 的 DDL 正文与逐字段中文注释。
- 责任域实际受众／动作值只放待签发占位配置，`default: DENY`；候选开关默认 `false`，默认启动只有 14 项正式目录可达。
- 容量与对象／密钥／扫描阈值、票据 TTL、流内复查预算、防重期均未冻结，不设线上默认；未覆盖档位与缺可证形状的请求失败关闭。
- F01–F07、`R1`–`R8`／`RA-G1`–`RA-G5`、`ASDB-Q*`／`G*`、`Q3`／`Q6`、`IDEM-02`／`REV-03`、`P0-BG`／`REL-05`／`REL-06`／`REL-11/12` 与方案 §9.2 验收矩阵保持 `GATE_PENDING`。

## 复验命令

在工程根目录 `dashu-artifact/` 原样执行：

```bash
gofmt -l ./cmd ./internal
go build ./...
go test ./... -count=1
go vet ./...
go test -race ./... -count=1
python3 scripts/check_contract_baseline.py
python3 scripts/check_schema_baseline.py
python3 scripts/check_go_quality.py
python3 scripts/check_lp_vectors.py
python3 scripts/check_gate_ledger.py
./scripts/run_pg_fixture.sh
./scripts/run_isolation_integration.sh
openspec validate dashu-artifact-dev --strict
```

`check_contract_baseline.py` 按 SHA-256 基线核对 9 份只读权威来源是否被改写，并复核 14 项目录、13 处「未单列响应约定」、3 个私有候选、评审稿状态字段、17 表结构与已登记六位码；`check_schema_baseline.py` 静态复核 17 表／242 字段逐行中文注释、命名约束与显式索引及方案 §7.1 事实清单映射；`check_go_quality.py` 复核 `gofmt`、≤120 列（Tab 按 8 列制表位）、函数 ≤80 物理行、中文有效注释比例、具名常量、无 `gomonkey` 与分层断言。`check_lp_vectors.py` 用 Python 独立实现成果方案 §3.2 的 `LP(x)`（4 字节无符号大端长度 + 原 UTF-8 字节）、`submission_key`／`commit_key` 派生与三类摘要，并与 `internal/domain/lp_test.go` 内联的同一批固定向量逐项比对；编码、`commit_key` 派生与向量仍待 `ASDB-Q4` 联签，只作组件向量证据。`check_gate_ledger.py` 静态核对 `docs/gate-ledger.md` 的 D10 六类冲突、37 条待决／`GATE_PENDING` 条目与三项门禁首份交付物，并断言无条目被提级、无硬编码候选动作／受众值；台账只登记承接位置、默认阻断、责任域与证据类型，不作放行证据。最后一条 `openspec` 命令在工作区根执行亦可，校验对象为变更 `dashu-artifact-dev`。

`run_pg_fixture.sh` 需本机 `initdb`／`pg_ctl`／`psql`／`createdb`；在工作区临时目录起仅监听 Unix socket 的隔离实例，加载同一份 `database/artifact/schema.sql`，以 `ARTIFACT_TEST_DSN` 执行 `TestFixture*` 正反例后停服清理。未配置 DSN 时 `go test ./...` 明确跳过这组夹具；缺工具链时脚本精确登记阻塞并退出。作用域／不变量／原回执正反例在单连接事务内逐例回滚；内容分支端到端例按锁外条件写与最终短事务提交，只在一次性临时实例内留痕并随实例销毁。夹具不执行正式空库初始化、回填或角色重授，`INLINE` 承载与 KMS 包封策略仍待 `ASDB-Q3`／F03／F04 首份交付物，默认失败关闭。

`run_isolation_integration.sh` 是可重复隔离联调入口：以 `ARTIFACT_IT_*` 独立前缀接收隔离身份／绑定／授权／策略／获批额度／设备证明／真实网关证据与固定 CA／叶证书，按依赖顺序补齐前置流程后沿用同一真实对象执行创建→分段→封存→原键读回→接纳证据→撤权复测→收尾，逐步记录 `X-Request-ID` 与断言。缺外部授权或真实网关证据时精确登记阻塞条件、已完成步骤与证据等级（模拟／真实组件／隔离端到端／正式验收），继续推进不受阻塞的静态与组件检查，绝不伪造成功、跨域直写业务表或以固定响应补齐；候选步骤只在 `ARTIFACT_IT_ENABLE_CANDIDATES=true` 显式开启时执行，证据顺序按 D13 的各档独立验收，不勾选适用 Case。

## 证据等级

静态基线核对、`openspec validate --strict`、隔离空库自洽与单测只作材料与组件证据；不宣称责任域联签、结构冻结、契约冻结、真实三分支联验或生产放行。真实联调与门禁首份交付物由责任域另行收证，归档不关闭门禁。
