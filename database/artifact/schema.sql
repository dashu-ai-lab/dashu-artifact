-- 大树统一成果服务成果库空库基线（评审稿，非冻结）：独立 PostgreSQL 15+ 库名建议 dashu_artifact / Schema 与库名 artifact。
-- 文件名统一为 schema.sql；代码目录按库名 artifact/ 隔离，即 ./database/{库名}/schema.sql（相对模块代码根），为 2026-12-29 最终裁决的唯一现行口径、不再变更。
-- 依据：大树总体技术方案-正式版-V3.5 §2/§2.0.1/§11（数据所有权及库表设计规范（强制），:1650）、大树统一成果服务技术方案-正式版-V1.0 §2/§4.4/§6/§7（:584 起的最小表粒度、关键字段表格与跨纪元持久化契约）、大树统一成果服务 API 接口详细设计-正式版-V1.0（只用于稳定标识、幂等键域、状态轴、head 决定与回执语义对齐）、02 - 数据库设计规范 V1.1（评审稿）§1–§7，以及 openspec/changes/2026-12-29-dashu-artifact-db/design.md 的库归属与精简首版清单裁决。
-- `dashu-ai-services` 仓与统一 database/ 根已不存在；统一根 <库名>.sql 正式空库入口、13 份基线名与 check_layout.py 的 SCHEMAS/SERVICES/expected/extra 登记／跨仓改造清单一并废弃，方案 §7.1「正式空库入口拟为…当前尚未建立该正式基线」与方案 §2.2「数据库入口见 dashu-ai-services/database/artifact/」只作历史口径登记。
-- 本文件不冒充正式空库初始化入口、不改 openspec/config.yaml、不参与通配执行、不启用候选、不宣称责任域联签／结构冻结／契约冻结／真实联验／生产放行；ASDB-Q1–ASDB-Q5 与 ASDB-G1–ASDB-G3 均为 GATE_PENDING。
-- 库归属按 DCG _review/standalone/ 六份独立候选库含 artifact 与 Q3/Q6 处理：送审口径，不是责任域签认，不写成第 14 个已登记逻辑库；12 核心部署单元、13 逻辑库／7 工程标识计数不变。
-- 所有环境共用同一套结构口径，不按环境复制、派生或改写 DDL，不设 candidate/、_review/、评审索引或第二套基线 SQL；环境差异只在连接、账号、凭据与授权配置。
-- 按方案 §7 收敛为精简首版 17 张表：合并同类事实（inline_payload／object_part_fact 的段事实并入 upload_part、成果来源事实并入 submission_item.source_set_digest、执行提交围栏与止写关闭并入 execution_fence、完整性查证独立只追加、接纳保护并入 retention_hold），逐接口命令表、对象字节全文／密文正文、成果明文正文、供应商原始报文、跨域镜像、全局事件收件箱（audit_outbox）、第二套基线一律不建。
-- 每个字段正上方紧贴一行中文 -- 注释「含义和用途；取值：范围、单位、是否可空等」，写出状态枚举与迁移、sha256: 加 64 位小写十六进制的摘要格式、单位 _bytes／_ms、UTC 时点、条件必填与由业务契约校验的部分；COMMENT ON TABLE 保留但不替代行上注释，不用 COMMENT ON COLUMN 替代。
-- 作用域由可信服务上下文 tenant_id／environment_ref 与稳定对象标识构成；用 NOT NULL／UNIQUE／CHECK 与 pk_/uk_/ck_/fk_ 命名约束及作用域组合外键兜底，不用可空列绕过唯一性，不设跨库引用。
-- 不存明文密钥／凭据、包封密钥字节、成果明文正文、供应商原始报文、跨域镜像、全文日志；业务、审计与技术日志分离。
-- 本文件内全部对象限于 artifact 单库单 Schema，无跨库外键、JOIN、共享写账号或分布式事务；域外只存稳定引用并由权威 API 在线校验。
-- 每个逻辑库独立执行；角色授权由责任域按需配置。仅用于全新空库自洽复核，不执行历史迁移、不回填、不做正式空库初始化。

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

CREATE SCHEMA artifact;

SET default_tablespace = '';
SET default_table_access_method = heap;

-- A · 执行围栏、容量作用域与提交批次 -----------------------------------------

CREATE TABLE artifact.execution_fence (
    -- 可信租户标识，与环境及原执行坐标构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出，不接受请求体自报。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及原执行坐标构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 同一执行跨纪元唯一的可接纳批次围栏标识，不含 epoch；取值：原生 uuid，必填，旧纪元关闭与新纪元接管共用此锚点。
    fence_id uuid NOT NULL,
    -- 根任务稳定引用，跨纪元查证坐标之一；取值：最多 256 字符，必填，任务终态仍由任务中心权威 API 在线校验。
    task_id varchar(256) NOT NULL,
    -- 确切尝试稳定引用，与任务及执行 ID 绑定原坐标；取值：最多 256 字符，必填，不以空串代替未知。
    attempt_id varchar(256) NOT NULL,
    -- 执行分支种类，三种互斥来源；取值：WORKFLOW／BACKGROUND／LOCAL 之一，必填，分支专属字段由业务契约校验，不建逐分支表。
    source_kind text NOT NULL,
    -- 成果用途，决定能否正式发布；取值：RELEASE 或 DEBUG，必填，DEBUG 不写正式可见成果，条件由业务契约复核。
    purpose text NOT NULL,
    -- 原执行标识，WORKFLOW 为 run_id、BACKGROUND／LOCAL 为 claim_id；取值：最多 256 字符，必填，不与 task_id 或 epoch 互代。
    source_execution_id varchar(256) NOT NULL,
    -- 当前获准推进的执行纪元；取值：bigint ≥1，必填，HTTP 用十进制字符串编码，拒绝前导零与溢出，由业务契约校验格式。
    current_epoch bigint NOT NULL,
    -- 被接管或已查证的原提交纪元；取值：bigint ≥1，可空，仅跨纪元恢复决定登记时必填，原证明中的 epoch 永不改写。
    original_epoch bigint,
    -- 围栏状态；取值：OPEN／ACCEPTED／CLOSED／RECOVERY 之一，必填，迁移方向单向（OPEN→ACCEPTED／CLOSED，CLOSED→RECOVERY 须治理决定），不按时间自动回退。
    fence_state text NOT NULL,
    -- 该执行当前唯一可接纳正式批次的稳定标识；取值：原生 uuid，可空，OPEN 时可空，ACCEPTED／CLOSED 时必填；同批次循环的稳定引用由业务契约校验，不建循环外键。
    admitted_submission_id uuid,
    -- 跨纪元恢复／关闭决定的稳定引用，交 ASDB-Q* 待决；取值：最多 512 字符，可空，RECOVERY 时必填，只授权指定原坐标、不授予一般写权。
    recovery_decision_ref varchar(512),
    -- 原写入关闭决定的稳定引用；取值：最多 512 字符，可空，已登记止写时必填，即使批次未创建也先持久止写记录。
    stop_decision_ref varchar(512),
    -- 止写关闭记录引用；取值：最多 512 字符，可空，与止写受理同事务登记，同键重放返回原值。
    closure_ref varchar(512),
    -- 止写受理时点；取值：UTC timestamptz，可空，有 closure_ref 时必填，只证明受理止写、不证明已排空。
    closed_at timestamptz,
    -- 权威排空时点；取值：UTC timestamptz，可空，closed_at ≤ drained_at ≤ checked_at 由业务契约核对，DRAINING 时保持空。
    drained_at timestamptz,
    -- 围栏创建时点；取值：UTC timestamptz，默认当前时点，必填。
    created_at timestamptz DEFAULT now() NOT NULL,
    -- 围栏有效变更时点；取值：UTC timestamptz，默认当前时点，必填，由写入方随有效变更更新，DEFAULT 不负责更新。
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_execution_fence PRIMARY KEY (tenant_id, environment_ref, fence_id),
    CONSTRAINT uk_execution_fence_coords UNIQUE (tenant_id, environment_ref, task_id, attempt_id, source_kind, purpose, source_execution_id),
    CONSTRAINT ck_execution_fence_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_execution_fence_kind CHECK (source_kind IN ('WORKFLOW', 'BACKGROUND', 'LOCAL')),
    CONSTRAINT ck_execution_fence_purpose CHECK (purpose IN ('RELEASE', 'DEBUG')),
    CONSTRAINT ck_execution_fence_state CHECK (fence_state IN ('OPEN', 'ACCEPTED', 'CLOSED', 'RECOVERY')),
    CONSTRAINT ck_execution_fence_epoch CHECK (current_epoch >= 1 AND (original_epoch IS NULL OR original_epoch >= 1)),
    CONSTRAINT ck_execution_fence_admitted CHECK (fence_state IN ('OPEN', 'RECOVERY') OR admitted_submission_id IS NOT NULL),
    CONSTRAINT ck_execution_fence_recovery CHECK (fence_state <> 'RECOVERY' OR (recovery_decision_ref IS NOT NULL AND original_epoch IS NOT NULL)),
    CONSTRAINT ck_execution_fence_closure CHECK (closure_ref IS NULL OR (stop_decision_ref IS NOT NULL AND closed_at IS NOT NULL)),
    CONSTRAINT ck_execution_fence_drained CHECK (drained_at IS NULL OR (closed_at IS NOT NULL AND drained_at >= closed_at))
);

COMMENT ON TABLE artifact.execution_fence IS '成果域拥有的同一执行跨纪元唯一可接纳围栏与原写入关闭事实；按不含 epoch 的原坐标唯一，旧纪元关闭、后继提交许可与最终提交在同一成果库锁序下互斥校验，止写受理不等于已排空';

CREATE INDEX idx_execution_fence_scope_state
    ON artifact.execution_fence (tenant_id, environment_ref, fence_state, created_at, fence_id);

CREATE TABLE artifact.storage_quota (
    -- 可信租户标识，与环境及容量作用域构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及容量作用域构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 获准的存储容量作用域稳定引用，不是模型周期硬额度；取值：最多 256 字符，必填，由批准的作用域限额计数契约给定。
    quota_scope_ref varchar(256) NOT NULL,
    -- 适用容量与保留策略的稳定引用；取值：最多 512 字符，必填，策略正文由权威 API 校验，本表不复制策略镜像。
    policy_ref varchar(512) NOT NULL,
    -- 批准容量上界；取值：bigint ≥0 字节（_bytes），必填，与 limit_items 独立限额，不计入模型 token 预算。
    limit_bytes bigint NOT NULL,
    -- 批准对象数上界；取值：bigint ≥0 项，必填，与 limit_bytes 独立限额。
    limit_items bigint NOT NULL,
    -- 当前预占字节；取值：bigint ≥0 字节（_bytes），默认 0，必填，锁行后复核非负计数与上限。
    reserved_bytes bigint DEFAULT 0 NOT NULL,
    -- 当前预占项数；取值：bigint ≥0 项，默认 0，必填，与预占字节同为原子计数。
    reserved_items bigint DEFAULT 0 NOT NULL,
    -- 已转占用字节；取值：bigint ≥0 字节（_bytes），默认 0，必填，额度耗尽拒绝新增。
    used_bytes bigint DEFAULT 0 NOT NULL,
    -- 已转占用项数；取值：bigint ≥0 项，默认 0，必填，可信物理清理后才释放。
    used_items bigint DEFAULT 0 NOT NULL,
    -- 记录创建时点；取值：UTC timestamptz，默认当前时点，必填。
    created_at timestamptz DEFAULT now() NOT NULL,
    -- 计数有效变更时点；取值：UTC timestamptz，默认当前时点，必填，由写入方随有效变更更新。
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_storage_quota PRIMARY KEY (tenant_id, environment_ref, quota_scope_ref),
    CONSTRAINT ck_storage_quota_scope CHECK (tenant_id <> '' AND environment_ref <> '' AND quota_scope_ref <> ''),
    CONSTRAINT ck_storage_quota_policy CHECK (policy_ref <> ''),
    CONSTRAINT ck_storage_quota_limits CHECK (limit_bytes >= 0 AND limit_items >= 0),
    CONSTRAINT ck_storage_quota_reserved CHECK (reserved_bytes >= 0 AND reserved_items >= 0),
    CONSTRAINT ck_storage_quota_used CHECK (used_bytes >= 0 AND used_items >= 0),
    CONSTRAINT ck_storage_quota_bytes_bound CHECK (reserved_bytes + used_bytes <= limit_bytes),
    CONSTRAINT ck_storage_quota_items_bound CHECK (reserved_items + used_items <= limit_items)
);

COMMENT ON TABLE artifact.storage_quota IS '成果域独立存储容量作用域与原子计数；按批准作用域锁行后复核非负计数和上限，额度耗尽拒绝新增，不篡改模型周期硬额度';

CREATE TABLE artifact.submission (
    -- 可信租户标识，与环境及批次标识构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出，不接受请求体自报。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及批次标识构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 一个确切执行正式批次的稳定标识，不可变原坐标锚点；取值：原生 uuid，必填，提交应答丢失只按原键读证，不换键重建。
    submission_id uuid NOT NULL,
    -- 所属跨纪元执行围栏稳定标识；取值：原生 uuid，必填，与作用域组合外键绑定，新批次须复核围栏为 OPEN。
    fence_id uuid NOT NULL,
    -- 根任务稳定引用，原坐标之一；取值：最多 256 字符，必填，任务终态归任务中心，只存稳定引用。
    task_id varchar(256) NOT NULL,
    -- 确切尝试稳定引用，原坐标之一；取值：最多 256 字符，必填，不同尝试不共用原提交键。
    attempt_id varchar(256) NOT NULL,
    -- 执行分支种类；取值：WORKFLOW／BACKGROUND／LOCAL 之一，必填，与围栏 source_kind 一致性由业务契约在受理事务复核。
    source_kind text NOT NULL,
    -- 成果用途；取值：RELEASE 或 DEBUG，必填，DEBUG 不得进入正式成果列表，由可见性契约校验。
    purpose text NOT NULL,
    -- 原执行标识；取值：最多 256 字符，必填，与围栏、清单和请求摘要同为不可更改的原坐标。
    source_execution_id varchar(256) NOT NULL,
    -- 原写入纪元；取值：bigint ≥1，必填，HTTP 用十进制字符串编码，不与其他分支纪元互换。
    execution_epoch bigint NOT NULL,
    -- 稳定服务提交方引用，原键比对的可信绑定之一；取值：最多 256 字符，必填，不接受自报身份。
    submitter_ref varchar(256) NOT NULL,
    -- 可信员工引用，与授权证据核对；取值：最多 256 字符，必填，Identity 域在线校验，不复制身份镜像。
    employee_ref varchar(256) NOT NULL,
    -- 治理授予的精确项目引用；取值：最多 256 字符，可空，明确无项目时为 NULL，不用空值伪造范围。
    project_ref varchar(256),
    -- 当前可信持有者／租约引用；取值：最多 256 字符，必填，当前准入由权威 API 在线校验。
    holder_ref varchar(256) NOT NULL,
    -- 锁定的生效配置引用；取值：最多 512 字符，必填，不以最新配置重算原绑定。
    config_ref varchar(512) NOT NULL,
    -- 获准存储策略引用，决定段大小与加密边界；取值：最多 512 字符，必填，策略正文不入库。
    storage_policy_ref varchar(512) NOT NULL,
    -- 适用的独立容量作用域引用；取值：最多 256 字符，必填，与作用域组合外键绑定配额行。
    quota_scope_ref varchar(256) NOT NULL,
    -- 规范化原提交键，由 LP(x) 编码派生；取值：artifact-submit-v1- 加 hex(SHA256(…))，最多 256 字符，必填，同键同参回原受理、同键异参拒绝。
    submission_key varchar(256) NOT NULL,
    -- 冻结清单规范摘要，按 slot 升序逐字段长度前缀编码；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，不与 dependency_manifest_digest 互代。
    manifest_digest varchar(71) NOT NULL,
    -- 规范化请求摘要，绑定完整原执行／项目／策略引用与清单摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，不含动态 token、时钟与追踪头。
    request_digest varchar(71) NOT NULL,
    -- 批次状态；取值：RESERVED／RECEIVING／VERIFYING／COMMITTED／QUARANTINED／RECOVERY_REQUIRED 之一，必填，迁移按方案 §4.2 单向推进，COMMITTED 不等于员工可见。
    state text NOT NULL,
    -- 阶段总截止；取值：UTC timestamptz，必填，严格大于创建时点，资格与租约在锁外复核后锁内核对。
    deadline_at timestamptz NOT NULL,
    -- 批次创建时点；取值：UTC timestamptz，默认当前时点，必填。
    created_at timestamptz DEFAULT now() NOT NULL,
    -- 本域操作状态更新时点；取值：UTC timestamptz，默认当前时点，必填，原坐标／清单／摘要不可改，仅本域操作状态可更新。
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_submission PRIMARY KEY (tenant_id, environment_ref, submission_id),
    CONSTRAINT uk_submission_coords UNIQUE (tenant_id, environment_ref, source_kind, purpose, task_id, attempt_id, source_execution_id, execution_epoch),
    CONSTRAINT uk_submission_key UNIQUE (tenant_id, environment_ref, submission_key),
    CONSTRAINT ck_submission_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_submission_kind CHECK (source_kind IN ('WORKFLOW', 'BACKGROUND', 'LOCAL')),
    CONSTRAINT ck_submission_purpose CHECK (purpose IN ('RELEASE', 'DEBUG')),
    CONSTRAINT ck_submission_state CHECK (state IN ('RESERVED', 'RECEIVING', 'VERIFYING', 'COMMITTED', 'QUARANTINED', 'RECOVERY_REQUIRED')),
    CONSTRAINT ck_submission_epoch CHECK (execution_epoch >= 1),
    CONSTRAINT ck_submission_manifest_digest CHECK (manifest_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_submission_request_digest CHECK (request_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_submission_key_format CHECK (submission_key LIKE 'artifact-submit-v1-%'),
    CONSTRAINT ck_submission_deadline CHECK (deadline_at > created_at),
    CONSTRAINT fk_submission_fence FOREIGN KEY (tenant_id, environment_ref, fence_id)
        REFERENCES artifact.execution_fence (tenant_id, environment_ref, fence_id),
    CONSTRAINT fk_submission_quota FOREIGN KEY (tenant_id, environment_ref, quota_scope_ref)
        REFERENCES artifact.storage_quota (tenant_id, environment_ref, quota_scope_ref)
);

COMMENT ON TABLE artifact.submission IS '成果域拥有的一个确切执行正式批次与原坐标；创建事务同时冻结清单项、容量预占与命令回执，原坐标／清单／请求摘要不可更改，唯一键兜底并发，冲突后按原键读取新快照';

CREATE INDEX idx_submission_scope_task
    ON artifact.submission (tenant_id, environment_ref, task_id, attempt_id, created_at, submission_id);

CREATE INDEX idx_submission_state_deadline
    ON artifact.submission (tenant_id, environment_ref, state, deadline_at, submission_id);

CREATE TABLE artifact.storage_reservation (
    -- 可信租户标识，与环境及批次构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及批次构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 原批次稳定标识，一批次仅一条容量占用；取值：原生 uuid，必填，与作用域组合外键绑定批次父行。
    submission_id uuid NOT NULL,
    -- 获准容量作用域引用；取值：最多 256 字符，必填，与作用域组合外键绑定配额行，锁序为先配额行再批次父行。
    quota_scope_ref varchar(256) NOT NULL,
    -- 获批策略引用；取值：最多 512 字符，必填，与批次 storage_policy_ref 一致性由业务契约校验。
    policy_ref varchar(512) NOT NULL,
    -- 创建时预占字节；取值：bigint ≥0 字节（_bytes），必填，未知保留预占、不重复释放。
    reserved_bytes bigint NOT NULL,
    -- 创建时预占项数；取值：bigint ≥0 项，必填，与字节独立限额。
    reserved_items bigint NOT NULL,
    -- 已转占用字节；取值：bigint ≥0 字节（_bytes），默认 0，必填，COMMITTED 时由预占转入。
    used_bytes bigint DEFAULT 0 NOT NULL,
    -- 已转占用项数；取值：bigint ≥0 项，默认 0，必填，COMMITTED 时由预占转入。
    used_items bigint DEFAULT 0 NOT NULL,
    -- 占用状态；取值：RESERVED／COMMITTED／RELEASED／UNKNOWN 之一，必填，提交转占用、可信物理清理后释放均在同一事务与配额行锁下原子执行。
    state text NOT NULL,
    -- 记录创建时点；取值：UTC timestamptz，默认当前时点，必填。
    created_at timestamptz DEFAULT now() NOT NULL,
    -- 占用有效变更时点；取值：UTC timestamptz，默认当前时点，必填，由写入方随有效变更更新。
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_storage_reservation PRIMARY KEY (tenant_id, environment_ref, submission_id),
    CONSTRAINT ck_storage_reservation_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_storage_reservation_policy CHECK (policy_ref <> ''),
    CONSTRAINT ck_storage_reservation_state CHECK (state IN ('RESERVED', 'COMMITTED', 'RELEASED', 'UNKNOWN')),
    CONSTRAINT ck_storage_reservation_reserved CHECK (reserved_bytes >= 0 AND reserved_items >= 0),
    CONSTRAINT ck_storage_reservation_used CHECK (used_bytes >= 0 AND used_items >= 0),
    CONSTRAINT ck_storage_reservation_bytes_bound CHECK (used_bytes <= reserved_bytes),
    CONSTRAINT ck_storage_reservation_items_bound CHECK (used_items <= reserved_items),
    CONSTRAINT fk_storage_reservation_quota FOREIGN KEY (tenant_id, environment_ref, quota_scope_ref)
        REFERENCES artifact.storage_quota (tenant_id, environment_ref, quota_scope_ref),
    CONSTRAINT fk_storage_reservation_submission FOREIGN KEY (tenant_id, environment_ref, submission_id)
        REFERENCES artifact.submission (tenant_id, environment_ref, submission_id)
);

COMMENT ON TABLE artifact.storage_reservation IS '成果域拥有的批次原容量占用；创建预占、提交转占用、可信物理清理后释放均在持有配额行及批次父行时原子执行，未知保留预占，不重复释放';

CREATE INDEX idx_storage_reservation_quota_state
    ON artifact.storage_reservation (tenant_id, environment_ref, quota_scope_ref, state);

-- B · 冻结清单项、段事实与封存校验 --------------------------------------------

CREATE TABLE artifact.submission_item (
    -- 可信租户标识，与环境及批次／slot 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及批次／slot 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 所属正式批次稳定标识；取值：原生 uuid，必填，与作用域组合外键绑定批次父行。
    submission_id uuid NOT NULL,
    -- 锁定文件槽号，清单按 slot 升序且同一 slot 唯一；取值：integer ≥1，必填，从 1 连续，由清单契约校验连续性。
    slot integer NOT NULL,
    -- 冻结文件上传稳定标识，段的身份锚点；取值：原生 uuid，必填，作用域内唯一，不可替换正文或换键重建。
    upload_id uuid NOT NULL,
    -- 受控展示名，属受控信息而非成果正文；取值：最多 512 字符，必填，不打印到敏感全文日志。
    display_name varchar(512) NOT NULL,
    -- 安全媒体类型；取值：最多 256 字符，必填，异常／重复媒体类型由业务契约在解码前后拒绝。
    media_type varchar(256) NOT NULL,
    -- 清单项角色；取值：ROOT_RESULT／PRIMARY／ATTACHMENT 之一，必填，ROOT_RESULT 每 WORKFLOW 正式批次恰一，其余模式按策略允许主项与附件。
    role text NOT NULL,
    -- 文件原明文字节数；取值：bigint ≥0 字节（_bytes），必填，限额在解码／读入前后复核，拒绝超量压缩。
    size_bytes bigint NOT NULL,
    -- 原明文字节的内容摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，不是 JSON 规范摘要、对象 ETag 或加密摘要。
    content_digest varchar(71) NOT NULL,
    -- 存储分支；取值：INLINE 或 OBJECT，必填，小段密文与大对象条件写的选择，决定段事实的字段适用条件。
    storage_kind text NOT NULL,
    -- 冻结的分段长度；取值：bigint ≥0 字节（_bytes），必填，与 part_count 及清单按序 parts[] 一致。
    part_size_bytes bigint NOT NULL,
    -- 冻结的段数；取值：integer ≥1，必填，按序段摘要由清单契约校验，不先受理任意段摘要。
    part_count integer NOT NULL,
    -- 确切父逻辑成果引用，续改时条件必填；取值：原生 uuid，可空，父版本三列须同时为空或同时非空。
    parent_artifact_id uuid,
    -- 确切父版本引用，续改时条件必填；取值：原生 uuid，可空，父版本不可修改、不跨租户或环境链接。
    parent_version_id uuid,
    -- 父版本内容摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，可空，与父 Ref 三列同时适用。
    parent_digest varchar(71),
    -- 冻结 slot 的来源集合规范摘要，合并方案 §7 成果来源事实；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，来源授权结果不写成永久 ACL。
    source_set_digest varchar(71) NOT NULL,
    -- 来源集合适用策略引用；取值：最多 512 字符，可空，缺项由来源权限契约校验，不建逐来源明细表。
    source_policy_ref varchar(512),
    -- 本项最终产生的不可变版本稳定引用；取值：原生 uuid，可空，最终提交事务按锁序回填，不设与后续版本表的循环外键。
    artifact_version_id uuid,
    -- 冻结时点；取值：UTC timestamptz，默认当前时点，必填，清单及父版本冻结后不可改。
    created_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_submission_item PRIMARY KEY (tenant_id, environment_ref, submission_id, slot),
    CONSTRAINT uk_submission_item_upload UNIQUE (tenant_id, environment_ref, upload_id),
    CONSTRAINT uk_submission_item_batch_upload UNIQUE (tenant_id, environment_ref, submission_id, upload_id),
    CONSTRAINT ck_submission_item_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_submission_item_slot CHECK (slot >= 1),
    CONSTRAINT ck_submission_item_role CHECK (role IN ('ROOT_RESULT', 'PRIMARY', 'ATTACHMENT')),
    CONSTRAINT ck_submission_item_storage_kind CHECK (storage_kind IN ('INLINE', 'OBJECT')),
    CONSTRAINT ck_submission_item_size CHECK (size_bytes >= 0 AND part_size_bytes >= 0 AND part_count >= 1),
    CONSTRAINT ck_submission_item_name CHECK (display_name <> '' AND media_type <> ''),
    CONSTRAINT ck_submission_item_content_digest CHECK (content_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_submission_item_source_digest CHECK (source_set_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_submission_item_parent_digest CHECK (parent_digest IS NULL OR parent_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_submission_item_parent_triple CHECK ((parent_artifact_id IS NULL AND parent_version_id IS NULL AND parent_digest IS NULL) OR (parent_artifact_id IS NOT NULL AND parent_version_id IS NOT NULL AND parent_digest IS NOT NULL)),
    CONSTRAINT fk_submission_item_submission FOREIGN KEY (tenant_id, environment_ref, submission_id)
        REFERENCES artifact.submission (tenant_id, environment_ref, submission_id)
);

COMMENT ON TABLE artifact.submission_item IS '成果域拥有的一个锁定文件槽与冻结清单项、父版本和来源集合摘要；完整清单、父版本与 upload_id 不可改，最终版本引用只由提交事务回填';

CREATE UNIQUE INDEX uk_submission_item_root
    ON artifact.submission_item (tenant_id, environment_ref, submission_id)
    WHERE role = 'ROOT_RESULT';

CREATE TABLE artifact.upload_part (
    -- 可信租户标识，与环境及 upload_id／part_no 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及 upload_id／part_no 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 所属批次稳定标识；取值：原生 uuid，必填，与 upload_id 由作用域组合外键共同绑定冻结清单项，防跨批次误关联。
    submission_id uuid NOT NULL,
    -- 冻结上传标识；取值：原生 uuid，必填，段身份为 (submission_id, slot, part_no)，本表按 upload_id／part_no 定位。
    upload_id uuid NOT NULL,
    -- 固定段号；取值：integer ≥1，必填，创建时冻结全部预期值，段号唯一且按序。
    part_no integer NOT NULL,
    -- 存储分支；取值：INLINE 或 OBJECT，必填，INLINE 为小段同事务认证密文、OBJECT 为大对象单次条件写后的确切版本事实。
    storage_kind text NOT NULL,
    -- 段写态；取值：PENDING／INTENT／VERIFIED／UNKNOWN 之一，必填，迁移 PENDING→INTENT→VERIFIED 或 UNKNOWN，未知不得推断未写。
    state text NOT NULL,
    -- 原清单冻结的期望段长度；取值：bigint ≥0 字节（_bytes），必填，与实际认证长度由业务契约比对。
    expected_size_bytes bigint NOT NULL,
    -- 原清单冻结的段明文摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，同段异参拒绝。
    plain_digest varchar(71) NOT NULL,
    -- 受管内容密钥稳定引用；取值：最多 512 字符，可空，PENDING 时为空，INTENT／VERIFIED 时必填，不存明文密钥或包封字节。
    key_ref varchar(512),
    -- 受管包封材料稳定引用，指向 key_envelope；取值：最多 512 字符，可空，INTENT／VERIFIED 时必填，历史 key_ref 轮换不覆盖。
    envelope_ref varchar(512),
    -- 一次性认证加密随机数稳定引用；取值：最多 128 字符，可空，INTENT／VERIFIED 时必填，同段只用于指定内容、不得复用。
    nonce varchar(128),
    -- 认证加密算法与版本标识；取值：最多 128 字符，可空，INTENT／VERIFIED 时必填，算法合法性由受控加密契约校验。
    crypto_schema varchar(128),
    -- 非用户路径的条件写私有对象键；取值：最多 1024 字符，可空，INLINE 必为空、OBJECT 必填，不存可访问 URL 或供应商凭据。
    object_key varchar(1024),
    -- 已验证的确切私有对象版本；取值：最多 256 字符，可空，OBJECT 且 VERIFIED 时必填，版本查证走固定受管适配器。
    object_version varchar(256),
    -- 已认证密文摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，可空，VERIFIED 时必填，不存密文字节正文或成果明文正文。
    cipher_digest varchar(71),
    -- 已确认实际存储长度；取值：bigint ≥0 字节（_bytes），可空，VERIFIED 时必填，与期望长度由业务契约核对。
    stored_size_bytes bigint,
    -- 唯一写意图登记时点；取值：UTC timestamptz，可空，INTENT／VERIFIED 时必填，过期围栏不能证明旧写者未在途。
    intent_at timestamptz,
    -- 段验证通过时点；取值：UTC timestamptz，可空，VERIFIED 时必填，与已验证段事实同域同事务写入。
    verified_at timestamptz,
    -- 唯一写者围栏稳定引用；取值：最多 512 字符，可空，INTENT／VERIFIED 时必填，并发重放只读现有事实。
    write_fence_ref varchar(512),
    -- 段事实有效变更时点；取值：UTC timestamptz，默认当前时点，必填，STATUS 受限迁移由写入方维护。
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_upload_part PRIMARY KEY (tenant_id, environment_ref, upload_id, part_no),
    CONSTRAINT ck_upload_part_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_upload_part_no CHECK (part_no >= 1),
    CONSTRAINT ck_upload_part_storage_kind CHECK (storage_kind IN ('INLINE', 'OBJECT')),
    CONSTRAINT ck_upload_part_state CHECK (state IN ('PENDING', 'INTENT', 'VERIFIED', 'UNKNOWN')),
    CONSTRAINT ck_upload_part_expected_size CHECK (expected_size_bytes >= 0),
    CONSTRAINT ck_upload_part_plain_digest CHECK (plain_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_upload_part_cipher_digest CHECK (cipher_digest IS NULL OR cipher_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_upload_part_stored_size CHECK (stored_size_bytes IS NULL OR stored_size_bytes >= 0),
    CONSTRAINT ck_upload_part_inline_object CHECK (storage_kind = 'OBJECT' OR (object_key IS NULL AND object_version IS NULL)),
    CONSTRAINT ck_upload_part_object_key CHECK (storage_kind <> 'OBJECT' OR object_key IS NOT NULL),
    CONSTRAINT ck_upload_part_object_version CHECK (storage_kind <> 'OBJECT' OR state <> 'VERIFIED' OR object_version IS NOT NULL),
    CONSTRAINT ck_upload_part_intent_fields CHECK (state NOT IN ('INTENT', 'VERIFIED') OR (key_ref IS NOT NULL AND envelope_ref IS NOT NULL AND nonce IS NOT NULL AND crypto_schema IS NOT NULL AND intent_at IS NOT NULL AND write_fence_ref IS NOT NULL)),
    CONSTRAINT ck_upload_part_verified_fields CHECK (state <> 'VERIFIED' OR (cipher_digest IS NOT NULL AND stored_size_bytes IS NOT NULL AND verified_at IS NOT NULL)),
    CONSTRAINT ck_upload_part_verified_time CHECK (verified_at IS NULL OR intent_at IS NULL OR verified_at >= intent_at),
    CONSTRAINT fk_upload_part_item FOREIGN KEY (tenant_id, environment_ref, submission_id, upload_id)
        REFERENCES artifact.submission_item (tenant_id, environment_ref, submission_id, upload_id)
);

COMMENT ON TABLE artifact.upload_part IS '成果域拥有的固定项第 N 段预期值与已验证段事实；合并小段密文与大对象确切版本的可核对事实，不存密文字节正文、成果明文正文、可访问 URL 或供应商凭据，原内容与 nonce 不可修改';

CREATE INDEX idx_upload_part_scope_state
    ON artifact.upload_part (tenant_id, environment_ref, state, part_no, upload_id);

CREATE TABLE artifact.artifact_operation (
    -- 可信租户标识，与环境及 operation_id 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及 operation_id 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 原阶段命令回执稳定标识，幂等查证锚点；取值：原生 uuid，必填，查询原操作不消费业务重试资格。
    operation_id uuid NOT NULL,
    -- 稳定服务调用方引用，与操作种类及原键构成幂等键域；取值：最多 256 字符，必填，不接受请求体自报身份。
    caller_ref varchar(256) NOT NULL,
    -- 操作种类；取值：非空文本，必填，种类合法性由命令受理契约校验，不按逐接口命令建表。
    kind text NOT NULL,
    -- 原幂等键，创建用 submission_key、封存用 commit_key；取值：最多 256 字符，必填，同键同参返原回执、同键异参由受理契约以 409002 拒绝。
    idempotency_key varchar(256) NOT NULL,
    -- 规范化请求摘要，绑定 Path、原键与规范化 Body、排除动态 token／时钟／追踪头；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填。
    request_digest varchar(71) NOT NULL,
    -- 所属正式批次稳定引用；取值：原生 uuid，必填，与作用域组合外键绑定，操作恢复不能生成新的业务提交。
    submission_id uuid NOT NULL,
    -- 原阶段命令状态；取值：ACCEPTED／VERIFYING／SUCCEEDED／FAILED／RECOVERY_REQUIRED 之一，必填，仅 SUCCEEDED 的证明引用非空，仅 FAILED 的失败码非空。
    status text NOT NULL,
    -- 原 HTTP 状态；取值：100–599 整数，必填，202 只表示已持久受理不表示终态，与最终提交的原回执原子写入。
    http_status integer NOT NULL,
    -- 持久回执稳定引用；取值：最多 512 字符，可空，成功时必填，回执不装内容、票据 URL 或秘密。
    receipt_ref varchar(512),
    -- 六位固定失败码；取值：最多 16 字符，可空，仅 status=FAILED 时必填，其余状态必空。
    failure_code varchar(16),
    -- 回执快照版本；取值：bigint ≥1，默认 1，必填，非 owner 不读，快照不复制成果正文。
    snapshot_revision bigint DEFAULT 1 NOT NULL,
    -- 限期验证租约时长；取值：bigint ≥1 毫秒（_ms），可空，由业务契约按当前资格期限给出，失去验证租约的旧进程不得提交。
    verification_lease_ms bigint,
    -- 限期验证租约截止；取值：UTC timestamptz，可空，失去验证租约的旧进程不得提交，数值由业务契约校验。
    lease_expires_at timestamptz,
    -- 原命令受理时点；取值：UTC timestamptz，默认当前时点，必填。
    created_at timestamptz DEFAULT now() NOT NULL,
    -- 状态有效变更时点；取值：UTC timestamptz，默认当前时点，必填，由写入方随有效变更更新。
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_artifact_operation PRIMARY KEY (tenant_id, environment_ref, operation_id),
    CONSTRAINT uk_artifact_operation_idempotency UNIQUE (tenant_id, environment_ref, caller_ref, kind, idempotency_key),
    CONSTRAINT ck_artifact_operation_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_artifact_operation_kind CHECK (kind <> '' AND caller_ref <> '' AND idempotency_key <> ''),
    CONSTRAINT ck_artifact_operation_digest CHECK (request_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_artifact_operation_status CHECK (status IN ('ACCEPTED', 'VERIFYING', 'SUCCEEDED', 'FAILED', 'RECOVERY_REQUIRED')),
    CONSTRAINT ck_artifact_operation_http_status CHECK (http_status BETWEEN 100 AND 599),
    CONSTRAINT ck_artifact_operation_failure CHECK ((status = 'FAILED') = (failure_code IS NOT NULL)),
    CONSTRAINT ck_artifact_operation_receipt CHECK (status <> 'SUCCEEDED' OR receipt_ref IS NOT NULL),
    CONSTRAINT ck_artifact_operation_revision CHECK (snapshot_revision >= 1),
    CONSTRAINT ck_artifact_operation_lease_ms CHECK (verification_lease_ms IS NULL OR verification_lease_ms >= 1),
    CONSTRAINT fk_artifact_operation_submission FOREIGN KEY (tenant_id, environment_ref, submission_id)
        REFERENCES artifact.submission (tenant_id, environment_ref, submission_id)
);

COMMENT ON TABLE artifact.artifact_operation IS '成果域拥有的通用原阶段命令去重与稳定回执；创建与最终提交的原回执原子写入，先鉴权再核对原键最后判业务状态，同键异参拒绝、未知按原键查证，操作恢复不生成新业务提交';

CREATE INDEX idx_artifact_operation_scope_status
    ON artifact.artifact_operation (tenant_id, environment_ref, status, created_at, operation_id);

CREATE TABLE artifact.content_verification (
    -- 可信租户标识，与环境及批次／slot／operation_id 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及批次／slot／operation_id 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 所属正式批次稳定标识；取值：原生 uuid，必填，与 slot 由作用域组合外键绑定冻结清单项。
    submission_id uuid NOT NULL,
    -- 被封存校验的文件槽号；取值：integer ≥1，必填，不能混用其他文件的扫描证据。
    slot integer NOT NULL,
    -- 受理该次验证的原阶段命令标识；取值：原生 uuid，必填，与作用域组合外键绑定，只追加不覆盖。
    operation_id uuid NOT NULL,
    -- 当前验证围栏稳定引用；取值：最多 512 字符，必填，最终提交须引用当前围栏，未验证不生成承诺。
    verification_fence_ref varchar(512) NOT NULL,
    -- 冻结清单规范摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，与本批次 manifest_digest 一致性由提交契约核对。
    manifest_digest varchar(71) NOT NULL,
    -- 完整文件明文内容摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，锁外验证后锁内复核。
    content_digest varchar(71) NOT NULL,
    -- 按序固定段版本／顺序事实摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，绑定固定段版本与顺序。
    part_facts_digest varchar(71) NOT NULL,
    -- 扫描策略稳定引用；取值：最多 512 字符，必填，策略正文由受控扫描适配器权威校验。
    scanner_policy_ref varchar(512) NOT NULL,
    -- 合规扫描证据稳定引用；取值：最多 512 字符，必填，不存扫描全文日志或供应商原始报文。
    scan_evidence_ref varchar(512) NOT NULL,
    -- 校验结论；取值：PASSED／REJECTED／UNKNOWN 之一，必填，一项错误不得部分提交正式批次，由业务契约按结果决定是否转 RECOVERY_REQUIRED。
    outcome text NOT NULL,
    -- 校验时点；取值：UTC timestamptz，默认当前时点，必填，追加事实按语义记录、不维护 updated_at。
    checked_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_content_verification PRIMARY KEY (tenant_id, environment_ref, submission_id, slot, operation_id),
    CONSTRAINT ck_content_verification_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_content_verification_slot CHECK (slot >= 1),
    CONSTRAINT ck_content_verification_fence CHECK (verification_fence_ref <> '' AND scanner_policy_ref <> '' AND scan_evidence_ref <> ''),
    CONSTRAINT ck_content_verification_manifest_digest CHECK (manifest_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_content_verification_content_digest CHECK (content_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_content_verification_part_digest CHECK (part_facts_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_content_verification_outcome CHECK (outcome IN ('PASSED', 'REJECTED', 'UNKNOWN')),
    CONSTRAINT fk_content_verification_item FOREIGN KEY (tenant_id, environment_ref, submission_id, slot)
        REFERENCES artifact.submission_item (tenant_id, environment_ref, submission_id, slot),
    CONSTRAINT fk_content_verification_operation FOREIGN KEY (tenant_id, environment_ref, operation_id)
        REFERENCES artifact.artifact_operation (tenant_id, environment_ref, operation_id)
);

COMMENT ON TABLE artifact.content_verification IS '成果域拥有的一次已受理封存文件校验事实；绑定固定段版本／顺序、认证校验结果与扫描证据，只追加，最终提交须引用当前验证围栏和合规结果';

CREATE INDEX idx_content_verification_fence
    ON artifact.content_verification (tenant_id, environment_ref, verification_fence_ref, checked_at);

-- C · 逻辑成果、不可变版本与提交证明 ------------------------------------------

CREATE TABLE artifact.artifact (
    -- 可信租户标识，与环境及 artifact_id 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及 artifact_id 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 逻辑成果稳定标识，Ref 中的 id；取值：原生 uuid，必填，不得只以名称或 id 推断最新即所需版本。
    artifact_id uuid NOT NULL,
    -- 成果归属主体稳定引用；取值：最多 256 字符，必填，元数据操作与实际读权独立，当前权限由权威 API 在线校验。
    owner_ref varchar(256) NOT NULL,
    -- 治理授予的精确项目引用；取值：最多 256 字符，可空，明确无项目时为 NULL，不由调用者任选。
    project_ref varchar(256),
    -- 当前获准 head 确切版本稳定引用；取值：原生 uuid，可空，新成果 head 初始为空，仅经 head 决定 CAS 条件推进，不设循环外键。
    head_version_id uuid,
    -- 逻辑成果创建时点；取值：UTC timestamptz，默认当前时点，必填。
    created_at timestamptz DEFAULT now() NOT NULL,
    -- head 有效变更时点；取值：UTC timestamptz，默认当前时点，必填，由 head 决定同事务更新。
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_artifact PRIMARY KEY (tenant_id, environment_ref, artifact_id),
    CONSTRAINT ck_artifact_scope CHECK (tenant_id <> '' AND environment_ref <> '' AND owner_ref <> '')
);

COMMENT ON TABLE artifact.artifact IS '成果域拥有的逻辑成果与当前获准 head；head 仅经明确允许且条件匹配推进，不按时间排序挑选版本、不修改历史版本，任何读取仍须验确切 head 的当前权限';

CREATE INDEX idx_artifact_scope_owner
    ON artifact.artifact (tenant_id, environment_ref, owner_ref, created_at, artifact_id);

CREATE TABLE artifact.artifact_version (
    -- 可信租户标识，与环境及 version_id 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及 version_id 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 不可变版本稳定标识，Ref 中的 version_id；取值：原生 uuid，必填，禁止 UPDATE 内容、来源与父版本。
    version_id uuid NOT NULL,
    -- 所属逻辑成果稳定标识；取值：原生 uuid，必填，与作用域组合外键绑定，目标版本须属于同一逻辑成果。
    artifact_id uuid NOT NULL,
    -- 产出该版本的正式批次稳定标识；取值：原生 uuid，必填，与 slot 由作用域组合外键绑定冻结清单项。
    submission_id uuid NOT NULL,
    -- 产出该版本的冻结文件槽号；取值：integer ≥1，必填，作用域＋submission＋slot 唯一，一个清单项恰一版本。
    slot integer NOT NULL,
    -- 续改父版本稳定引用；取值：原生 uuid，可空，同一逻辑成果同域自引用外键，父版本不可修改且并发续改可形成不可变分支。
    parent_version_id uuid,
    -- 显式来源父 Ref 稳定引用；取值：最多 512 字符，可空，跨项目或生成不同成果须按已授权来源建新逻辑成果。
    source_parent_ref varchar(512),
    -- 该版本实际内容字节摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，与 root_result_ref 及 Engine result_write_digest 原样一致。
    content_digest varchar(71) NOT NULL,
    -- 版本实际内容字节数；取值：bigint ≥0 字节（_bytes），必填，与清单 size_bytes 由提交契约核对。
    size_bytes bigint NOT NULL,
    -- 安全媒体类型；取值：最多 256 字符，必填，不以重编码后摘要替换原字节。
    media_type varchar(256) NOT NULL,
    -- 受控版本名称，属受控信息而非成果正文；取值：最多 512 字符，必填，不进敏感全文日志。
    name varchar(512) NOT NULL,
    -- 内部对象定位稳定引用，只由内部适配器读取；取值：最多 512 字符，必填，不返回可访问 URL 或供应商凭据。
    storage_locator_ref varchar(512) NOT NULL,
    -- 版本创建时点；取值：UTC timestamptz，默认当前时点，必填，追加事实不维护 updated_at。
    created_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_artifact_version PRIMARY KEY (tenant_id, environment_ref, version_id),
    CONSTRAINT uk_artifact_version_ref UNIQUE (tenant_id, environment_ref, artifact_id, version_id),
    CONSTRAINT uk_artifact_version_item UNIQUE (tenant_id, environment_ref, submission_id, slot),
    CONSTRAINT ck_artifact_version_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_artifact_version_slot CHECK (slot >= 1),
    CONSTRAINT ck_artifact_version_size CHECK (size_bytes >= 0),
    CONSTRAINT ck_artifact_version_digest CHECK (content_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_artifact_version_name CHECK (name <> '' AND media_type <> '' AND storage_locator_ref <> ''),
    CONSTRAINT fk_artifact_version_artifact FOREIGN KEY (tenant_id, environment_ref, artifact_id)
        REFERENCES artifact.artifact (tenant_id, environment_ref, artifact_id),
    CONSTRAINT fk_artifact_version_item FOREIGN KEY (tenant_id, environment_ref, submission_id, slot)
        REFERENCES artifact.submission_item (tenant_id, environment_ref, submission_id, slot),
    CONSTRAINT fk_artifact_version_parent FOREIGN KEY (tenant_id, environment_ref, parent_version_id)
        REFERENCES artifact.artifact_version (tenant_id, environment_ref, version_id)
);

COMMENT ON TABLE artifact.artifact_version IS '成果域拥有的不可变版本与版本谱系；scope＋submission＋slot 唯一，同域组合外键绑定逻辑成果与清单项，续改父版本同域并授权，禁止改写内容／来源／父版本';

CREATE INDEX idx_artifact_version_scope_artifact
    ON artifact.artifact_version (tenant_id, environment_ref, artifact_id, created_at, version_id);

CREATE TABLE artifact.commitment (
    -- 可信租户标识，与环境及 proof_ref 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及 proof_ref 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 独立不透明提交证明标识，不是读取凭据；取值：原生 uuid，必填，按原坐标或 proof_ref 在主库查证，不生成缺失证明。
    proof_ref uuid NOT NULL,
    -- 所属正式批次稳定标识；取值：原生 uuid，必填，一批次恰一条证明，与作用域组合外键绑定。
    submission_id uuid NOT NULL,
    -- 产出证明的原封存命令标识；取值：原生 uuid，必填，与作用域组合外键绑定，证明和版本／关联同事务写入。
    operation_id uuid NOT NULL,
    -- 冻结清单规范摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，明细由被冻结关联的 Ref 重建。
    manifest_digest varchar(71) NOT NULL,
    -- WORKFLOW 根结果确切版本引用；取值：原生 uuid，可空，仅 WORKFLOW/RELEASE 分支必填，由提交契约校验条件必填。
    root_version_id uuid,
    -- 原执行输出摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，可空，与 Engine result_write_digest 一致性由业务契约校验。
    output_digest varchar(71),
    -- 当前授权证据稳定引用；取值：最多 512 字符，必填，锁外核验后锁内复核，不存凭据正文。
    authorization_evidence_ref varchar(512) NOT NULL,
    -- 合规扫描证据稳定引用；取值：最多 512 字符，必填，指向本域封存校验事实，不存扫描全文。
    scan_evidence_ref varchar(512) NOT NULL,
    -- 最终提交引用的当前验证围栏；取值：最多 512 字符，必填，不与过期或其他文件的证据混用。
    verification_fence_ref varchar(512) NOT NULL,
    -- 提交时点；取值：UTC timestamptz，默认当前时点，必填，追加事实只按原键查证、不改写。
    committed_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_commitment PRIMARY KEY (tenant_id, environment_ref, proof_ref),
    CONSTRAINT uk_commitment_submission UNIQUE (tenant_id, environment_ref, submission_id),
    CONSTRAINT uk_commitment_operation UNIQUE (tenant_id, environment_ref, operation_id),
    CONSTRAINT ck_commitment_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_commitment_manifest_digest CHECK (manifest_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_commitment_output_digest CHECK (output_digest IS NULL OR output_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_commitment_evidence CHECK (authorization_evidence_ref <> '' AND scan_evidence_ref <> '' AND verification_fence_ref <> ''),
    CONSTRAINT fk_commitment_submission FOREIGN KEY (tenant_id, environment_ref, submission_id)
        REFERENCES artifact.submission (tenant_id, environment_ref, submission_id),
    CONSTRAINT fk_commitment_operation FOREIGN KEY (tenant_id, environment_ref, operation_id)
        REFERENCES artifact.artifact_operation (tenant_id, environment_ref, operation_id)
);

COMMENT ON TABLE artifact.commitment IS '成果域拥有的原成果批次不可变提交证明；证明与版本／关联同事务写入且只追加，按原坐标或 proof_ref 主库查证，完整性查证不得覆盖原 commitment';

CREATE INDEX idx_commitment_scope_committed
    ON artifact.commitment (tenant_id, environment_ref, committed_at, proof_ref);

CREATE TABLE artifact.integrity_check (
    -- 可信租户标识，与环境及 check_id 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及 check_id 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 一次完整性查证的稳定标识，只追加；取值：原生 uuid，必填，历史审计无需再创建一次查证。
    check_id uuid NOT NULL,
    -- 被查证的独立原提交证明标识；取值：原生 uuid，必填，与作用域组合外键绑定，查证不改写原证明。
    proof_ref uuid NOT NULL,
    -- 确切版本集合规范摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，与 ACCEPTANCE 回执的精确版本集核对。
    version_set_digest varchar(71) NOT NULL,
    -- 保留状态修订号；取值：bigint ≥0，必填，由保留契约给定，历史修订不可覆盖。
    retention_revision bigint NOT NULL,
    -- 查证结论；取值：VERIFIED／MISMATCH／EXPIRED／UNKNOWN 之一，必填，未知与明确失败分开，不推断未写。
    outcome text NOT NULL,
    -- 限时完整性证据稳定引用；取值：最多 512 字符，必填，使用者核对适用范围及时效，证据正文不入库。
    evidence_ref varchar(512) NOT NULL,
    -- 本次查证时点；取值：UTC timestamptz，默认当前时点，必填，主库时钟为准。
    checked_at timestamptz DEFAULT now() NOT NULL,
    -- 查证证据有效期截止；取值：UTC timestamptz，必填，严格大于查证时点，过期不得作为接纳依据。
    expires_at timestamptz NOT NULL,
    CONSTRAINT pk_integrity_check PRIMARY KEY (tenant_id, environment_ref, check_id),
    CONSTRAINT uk_integrity_check_evidence UNIQUE (tenant_id, environment_ref, proof_ref, evidence_ref),
    CONSTRAINT ck_integrity_check_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_integrity_check_digest CHECK (version_set_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_integrity_check_revision CHECK (retention_revision >= 0),
    CONSTRAINT ck_integrity_check_outcome CHECK (outcome IN ('VERIFIED', 'MISMATCH', 'EXPIRED', 'UNKNOWN')),
    CONSTRAINT ck_integrity_check_evidence CHECK (evidence_ref <> ''),
    CONSTRAINT ck_integrity_check_window CHECK (expires_at > checked_at),
    CONSTRAINT fk_integrity_check_commitment FOREIGN KEY (tenant_id, environment_ref, proof_ref)
        REFERENCES artifact.commitment (tenant_id, environment_ref, proof_ref)
);

COMMENT ON TABLE artifact.integrity_check IS '成果域拥有的一次可核对完整性查证；按确切 proof、版本集合摘要、保留状态修订、结论、时点和截止只追加记录，不能覆盖原 commitment';

CREATE INDEX idx_integrity_check_scope_proof
    ON artifact.integrity_check (tenant_id, environment_ref, proof_ref, checked_at);

-- D · head 决定、票据、密钥包封与保留清理 -------------------------------------

CREATE TABLE artifact.artifact_head_decision (
    -- 可信租户标识，与环境及 decision_ref 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及 decision_ref 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 一条原 head 决定的稳定引用，任务中心在独立终态接纳事务之后发出；取值：最多 256 字符，必填，不持治理数据库锁。
    decision_ref varchar(256) NOT NULL,
    -- 被推进的逻辑成果稳定标识；取值：原生 uuid，必填，与作用域组合外键绑定，目标版本须属于同一逻辑成果。
    artifact_id uuid NOT NULL,
    -- 稳定服务调用方引用；取值：最多 256 字符，必填，与幂等键构成唯一键域，不接受自报身份。
    caller_ref varchar(256) NOT NULL,
    -- 原决定幂等键；取值：最多 256 字符，必填，同键同参且仍获查证权只返回第一次决定的结果。
    idempotency_key varchar(256) NOT NULL,
    -- 规范化请求摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，同键异参由受理契约拒绝。
    request_digest varchar(71) NOT NULL,
    -- 期望当前 head 确切版本引用；取值：原生 uuid，可空，首次期望 head 明确为空，与期望摘要须同时为空或同时非空。
    expected_head_version_id uuid,
    -- 期望当前 head 内容摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，可空，与期望版本引用成对适用。
    expected_head_digest varchar(71),
    -- 决定指向的新 head 确切版本；取值：原生 uuid，必填，由四列作用域组合外键绑定同逻辑成果的确切版本。
    new_head_version_id uuid NOT NULL,
    -- 新 head 内容摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，与确切版本由提交契约核对。
    new_head_digest varchar(71) NOT NULL,
    -- 已接纳根任务稳定引用；取值：最多 256 字符，必填，任务终态归任务中心，只存稳定引用。
    accepted_task_id varchar(256) NOT NULL,
    -- 已接纳确切尝试稳定引用；取值：最多 256 字符，必填，与任务、原决定绑定比对。
    accepted_attempt_id varchar(256) NOT NULL,
    -- 授权证据稳定引用；取值：最多 512 字符，必填，锁外核验当前来源／项目权限与可读性，证据正文不入库。
    authorization_evidence_ref varchar(512) NOT NULL,
    -- 决定终结状态；取值：APPLIED／CONFLICT／REJECTED／UNKNOWN 之一，必填，CAS 成功或已确认冲突回执与该决定同事务持久且只追加。
    status text NOT NULL,
    -- 原 HTTP 状态；取值：100–599 整数，必填，当前权限核验后读原回执，不二次更新 head。
    http_status integer NOT NULL,
    -- 终结回执稳定引用；取值：最多 512 字符，必填，不装成果正文、票据 URL 或秘密。
    receipt_ref varchar(512) NOT NULL,
    -- 决定记录时点；取值：UTC timestamptz，默认当前时点，必填，即使后续 head 已变化也不改写原决定。
    recorded_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_artifact_head_decision PRIMARY KEY (tenant_id, environment_ref, decision_ref),
    CONSTRAINT uk_artifact_head_decision_idempotency UNIQUE (tenant_id, environment_ref, caller_ref, idempotency_key),
    CONSTRAINT ck_artifact_head_decision_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_artifact_head_decision_key CHECK (decision_ref <> '' AND caller_ref <> '' AND idempotency_key <> ''),
    CONSTRAINT ck_artifact_head_decision_request_digest CHECK (request_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_artifact_head_decision_expected_digest CHECK (expected_head_digest IS NULL OR expected_head_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_artifact_head_decision_expected_pair CHECK ((expected_head_version_id IS NULL AND expected_head_digest IS NULL) OR (expected_head_version_id IS NOT NULL AND expected_head_digest IS NOT NULL)),
    CONSTRAINT ck_artifact_head_decision_new_digest CHECK (new_head_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_artifact_head_decision_status CHECK (status IN ('APPLIED', 'CONFLICT', 'REJECTED', 'UNKNOWN')),
    CONSTRAINT ck_artifact_head_decision_http_status CHECK (http_status BETWEEN 100 AND 599),
    CONSTRAINT ck_artifact_head_decision_evidence CHECK (accepted_task_id <> '' AND accepted_attempt_id <> '' AND authorization_evidence_ref <> '' AND receipt_ref <> ''),
    CONSTRAINT fk_artifact_head_decision_artifact FOREIGN KEY (tenant_id, environment_ref, artifact_id)
        REFERENCES artifact.artifact (tenant_id, environment_ref, artifact_id),
    CONSTRAINT fk_artifact_head_decision_target FOREIGN KEY (tenant_id, environment_ref, artifact_id, new_head_version_id)
        REFERENCES artifact.artifact_version (tenant_id, environment_ref, artifact_id, version_id)
);

COMMENT ON TABLE artifact.artifact_head_decision IS '成果域拥有的一条原 head 决定及终结回执；按 §4.4 锁序 CAS 与回执原子提交、只追加，目标版本由作用域组合外键限定同一逻辑成果，首次期望 head 明确为空，不二次更新 head';

CREATE INDEX idx_artifact_head_decision_scope_artifact
    ON artifact.artifact_head_decision (tenant_id, environment_ref, artifact_id, recorded_at);

CREATE TABLE artifact.access_ticket (
    -- 可信租户标识，与环境及 ticket_id 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及 ticket_id 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 一次原签发的票据稳定标识；取值：原生 uuid，必填，过期票据仍保留原命令／截止防重记录，不因 TTL 删除后重签原键。
    ticket_id uuid NOT NULL,
    -- 可信员工引用；取值：最多 256 字符，必填，当前主体身份由 Identity 域在线校验。
    employee_ref varchar(256) NOT NULL,
    -- 已批准设备绑定引用；取值：最多 256 字符，必填，实际读取仍按当前权限与设备逐次核验。
    device_ref varchar(256) NOT NULL,
    -- 治理授予的精确项目引用；取值：最多 256 字符，可空，明确无项目时为 NULL。
    project_ref varchar(256),
    -- 确切逻辑成果标识；取值：原生 uuid，必填，与作用域组合外键绑定，不按 head 推断版本。
    artifact_id uuid NOT NULL,
    -- 确切不可变版本标识；取值：原生 uuid，必填，与 artifact_id 由作用域组合外键绑定同一逻辑成果的确切版本。
    version_id uuid NOT NULL,
    -- 确切版本内容摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，与版本 content_digest 一致性由签发契约校验。
    digest varchar(71) NOT NULL,
    -- 唯一原动作；取值：READ 或 DOWNLOAD，必填，不得续签或追认为另一动作。
    action text NOT NULL,
    -- 原签发键的稳定引用／规范化绑定值；取值：最多 256 字符，必填，与主体和设备构成幂等键域，不存令牌、受管 URL 或明文凭据。
    ticket_key_ref varchar(256) NOT NULL,
    -- 规范化签发请求摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，同键同参且目前有权才返回原受管固定 URL。
    request_digest varchar(71) NOT NULL,
    -- 签发时点；取值：UTC timestamptz，默认当前时点，必填。
    issued_at timestamptz DEFAULT now() NOT NULL,
    -- 原绝对有效截止；取值：UTC timestamptz，必填，严格大于签发时点，原期限永不更新。
    expires_at timestamptz NOT NULL,
    CONSTRAINT pk_access_ticket PRIMARY KEY (tenant_id, environment_ref, ticket_id),
    CONSTRAINT uk_access_ticket_binding UNIQUE (tenant_id, environment_ref, employee_ref, device_ref, ticket_key_ref),
    CONSTRAINT ck_access_ticket_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_access_ticket_subject CHECK (employee_ref <> '' AND device_ref <> '' AND ticket_key_ref <> ''),
    CONSTRAINT ck_access_ticket_action CHECK (action IN ('READ', 'DOWNLOAD')),
    CONSTRAINT ck_access_ticket_digest CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_access_ticket_request_digest CHECK (request_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_access_ticket_window CHECK (expires_at > issued_at),
    CONSTRAINT fk_access_ticket_artifact FOREIGN KEY (tenant_id, environment_ref, artifact_id)
        REFERENCES artifact.artifact (tenant_id, environment_ref, artifact_id),
    CONSTRAINT fk_access_ticket_version FOREIGN KEY (tenant_id, environment_ref, artifact_id, version_id)
        REFERENCES artifact.artifact_version (tenant_id, environment_ref, artifact_id, version_id)
);

COMMENT ON TABLE artifact.access_ticket IS '成果域拥有的一次原访问签发的引用与绑定；scope＋主体＋device＋key 唯一，原期限永不更新，不存令牌、明文 URL 或凭据，同键仅当目前有权返回原受管固定 URL';

CREATE INDEX idx_access_ticket_scope_expires
    ON artifact.access_ticket (tenant_id, environment_ref, expires_at, ticket_id);

CREATE TABLE artifact.key_envelope (
    -- 可信租户标识，与环境及 envelope_id 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及 envelope_id 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 被保护内容密钥包封记录的稳定标识；取值：原生 uuid，必填，只使用受管包封密钥。
    envelope_id uuid NOT NULL,
    -- 已批准 KMS 密钥版本引用；取值：最多 256 字符，必填，读历史版本须保留确切可用 key_ref，轮换不覆盖历史对象。
    key_version_ref varchar(256) NOT NULL,
    -- 受管包封材料稳定引用，不存明文内容密钥或包封字节正文；取值：最多 512 字符，必填，作用域内唯一，解封走受控 KMS 适配器。
    wrapped_key_ref varchar(512) NOT NULL,
    -- 认证加密／包封算法与版本标识；取值：最多 128 字符，必填，算法合法性由受控密钥契约校验。
    algorithm varchar(128) NOT NULL,
    -- 包封创建时点；取值：UTC timestamptz，默认当前时点，必填，新增或获准重包封不改原内容摘要。
    created_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_key_envelope PRIMARY KEY (tenant_id, environment_ref, envelope_id),
    CONSTRAINT uk_key_envelope_wrapped UNIQUE (tenant_id, environment_ref, wrapped_key_ref),
    CONSTRAINT ck_key_envelope_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_key_envelope_ref CHECK (key_version_ref <> '' AND wrapped_key_ref <> '' AND algorithm <> '')
);

COMMENT ON TABLE artifact.key_envelope IS '成果域拥有的被保护内容密钥包封记录；只存受管密钥版本与包封材料稳定引用，不能从数据库直接获得明文内容密钥，轮换保留原版本能力';

CREATE TABLE artifact.retention_hold (
    -- 可信租户标识，与环境及 hold_id 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及 hold_id 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 经核验保留或清理限制稳定标识；取值：原生 uuid，必填，禁止普通运行角色自行解除。
    hold_id uuid NOT NULL,
    -- 被保护对象或确切版本稳定引用；取值：最多 512 字符，必填，清理前按统一锁序复核 hold 与无在途写。
    subject_ref varchar(512) NOT NULL,
    -- 保留原因种类；取值：IN_FLIGHT／RECOVERY／ACCEPTANCE／LEGAL／AUDIT 之一，必填，原未知、在途、恢复占用、法规／审计要求均阻止内容销毁。
    kind text NOT NULL,
    -- 获准决定稳定引用；取值：最多 512 字符，必填，ACCEPTANCE 时为原 acceptance_id，决定属权威域只存稳定引用。
    decision_ref varchar(512) NOT NULL,
    -- 保护状态；取值：ACTIVE 或 RELEASED，必填，已释放保留可查原事实、不重建或续期。
    state text NOT NULL,
    -- 接纳保护回执稳定引用；取值：最多 512 字符，可空，kind=ACCEPTANCE 时必填，只由 A14 原决定出证后释放。
    hold_ref varchar(512),
    -- 接纳保护截止；取值：UTC timestamptz，可空，kind=ACCEPTANCE 时必填，PENDING／UNKNOWN／到期不释放。
    accept_before timestamptz,
    -- 保留截止；取值：UTC timestamptz，可空，明确无期限时为 NULL，须不早于记录时点，首期不假定固定 30 天为生产合法期限。
    retain_until timestamptz,
    -- 决定记录时点；取值：UTC timestamptz，默认当前时点，必填。
    recorded_at timestamptz DEFAULT now() NOT NULL,
    -- 状态有效变更时点；取值：UTC timestamptz，默认当前时点，必填，由写入方随有效变更更新。
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_retention_hold PRIMARY KEY (tenant_id, environment_ref, hold_id),
    CONSTRAINT uk_retention_hold_decision UNIQUE (tenant_id, environment_ref, subject_ref, kind, decision_ref),
    CONSTRAINT ck_retention_hold_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_retention_hold_subject CHECK (subject_ref <> '' AND decision_ref <> ''),
    CONSTRAINT ck_retention_hold_kind CHECK (kind IN ('IN_FLIGHT', 'RECOVERY', 'ACCEPTANCE', 'LEGAL', 'AUDIT')),
    CONSTRAINT ck_retention_hold_state CHECK (state IN ('ACTIVE', 'RELEASED')),
    CONSTRAINT ck_retention_hold_acceptance CHECK (kind <> 'ACCEPTANCE' OR (hold_ref IS NOT NULL AND accept_before IS NOT NULL)),
    CONSTRAINT ck_retention_hold_until CHECK (retain_until IS NULL OR retain_until >= recorded_at)
);

COMMENT ON TABLE artifact.retention_hold IS '成果域拥有的经核验保留或清理限制与接纳保护；持久获准决定、按统一锁序复核，未决／在途／恢复占用／法规审计要求禁止内容销毁，禁止普通运行角色自行解除';

CREATE INDEX idx_retention_hold_scope_state
    ON artifact.retention_hold (tenant_id, environment_ref, state, subject_ref);

CREATE TABLE artifact.retention_event (
    -- 可信租户标识，与环境及 event_id 构成隔离作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 可信部署环境引用，与租户及 event_id 构成隔离作用域；取值：最多 256 字符，必填，由受信服务上下文给出。
    environment_ref varchar(256) NOT NULL,
    -- 一次可核对销毁／回收事实稳定标识，兼永久防重墓碑；取值：原生 uuid，必填，只追加不可改、只存最小元数据。
    event_id uuid NOT NULL,
    -- 精确私有对象或确切版本稳定引用；取值：最多 512 字符，必填，禁止重用对象键或删除别的版本。
    object_or_version_ref varchar(512) NOT NULL,
    -- 获准保留／清理决定稳定引用；取值：最多 512 字符，必填，清理前须读回原意图、对象版本、批次状态与独立治理查证。
    decision_ref varchar(512) NOT NULL,
    -- 原清理命令键；取值：最多 256 字符，必填，物理删除应答丢失只读查证，不以列表为空作为安全证据。
    operation_key varchar(256) NOT NULL,
    -- 清理状态；取值：INTENDED／DELETED／UNKNOWN／REJECTED 之一，必填，物理结果未知按原键查证，不复活原对象。
    state text NOT NULL,
    -- 可信回收证据稳定引用；取值：最多 512 字符，必填，不存正文、凭据或全文日志。
    evidence_ref varchar(512) NOT NULL,
    -- 事实记录时点；取值：UTC timestamptz，默认当前时点，必填，追加事实不维护 updated_at。
    recorded_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_retention_event PRIMARY KEY (tenant_id, environment_ref, event_id),
    CONSTRAINT uk_retention_event_operation UNIQUE (tenant_id, environment_ref, operation_key),
    CONSTRAINT ck_retention_event_scope CHECK (tenant_id <> '' AND environment_ref <> ''),
    CONSTRAINT ck_retention_event_refs CHECK (object_or_version_ref <> '' AND decision_ref <> '' AND operation_key <> '' AND evidence_ref <> ''),
    CONSTRAINT ck_retention_event_state CHECK (state IN ('INTENDED', 'DELETED', 'UNKNOWN', 'REJECTED'))
);

COMMENT ON TABLE artifact.retention_event IS '成果域拥有的一次可核对销毁／回收事实（清理日志）；只追加不可改，销毁前须有原许可、意图与无引用证据，物理结果未知按原键查证，永久防重墓碑不保留正文';

CREATE INDEX idx_retention_event_scope_subject
    ON artifact.retention_event (tenant_id, environment_ref, object_or_version_ref, recorded_at);
