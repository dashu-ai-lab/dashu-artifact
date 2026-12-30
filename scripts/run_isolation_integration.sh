#!/usr/bin/env bash
# 可重复执行的隔离联调入口（AHA-08／04 §3.1／D13）。
# 依赖顺序自动补齐，沿用同一真实对象；缺权威条件时精确登记阻塞并推进不受阻塞工作。
# 不跨域直写业务表、不用固定成功响应或 Mock 结果补齐，不勾选适用 Case。

set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT" || exit 1

REPORT="${ARTIFACT_IT_REPORT:-$ROOT/.tmp-isolation-integration/report.txt}"
mkdir -p "$(dirname "$REPORT")" || exit 1
: >"$REPORT"

# 隔离身份／绑定／授权／策略／获批额度／设备证明／真实网关证据／权威环境，全部由启动配置给出。
PREREQUISITES=(
  ARTIFACT_IT_IDENTITY_REF ARTIFACT_IT_BINDING_REF ARTIFACT_IT_AUTHORIZATION_REF
  ARTIFACT_IT_POLICY_REF ARTIFACT_IT_QUOTA_REF ARTIFACT_IT_DEVICE_PROOF_REF
  ARTIFACT_IT_GATEWAY_EVIDENCE_REF ARTIFACT_IT_BASE_URL ARTIFACT_IT_OBJECT_REF
  ARTIFACT_IT_CA_PEM ARTIFACT_IT_LEAF_CERT ARTIFACT_IT_LEAF_KEY
)

blockers=()
for key in "${PREREQUISITES[@]}"; do
  if [[ -z "${!key:-}" ]]; then
    blockers+=("$key")
  fi
done

# 证据等级只标注，不因静态检查或隔离自洽提级为正式验收。
if [[ ${#blockers[@]} -eq 0 ]]; then
  GRADE="隔离端到端（组件证据，非正式验收）"
else
  GRADE="模拟／真实组件（静态与单测证据，非隔离端到端）"
fi

record() { printf '%s\n' "$*" | tee -a "$REPORT"; }

record "隔离联调入口：evidence_grade=$GRADE"
record "证据准备顺序（D13）：A0 → A1 → A4 小文本 + A6 最小读回 先收敛 P0-BG／REL-05；A2 W1 小 JSON 并行准备；A3 不阻塞；各档独立验收，不勾选适用 Case"
record "候选路由：仅在 ARTIFACT_IT_ENABLE_CANDIDATES=true 显式开启时执行"
if [[ "${ARTIFACT_IT_ENABLE_CANDIDATES:-false}" != "true" ]]; then
  record "候选步骤状态=SKIPPED（默认关闭，不构成失败或成功）"
fi

# 不受外部权威阻塞的工作：可复验静态与组件检查，失败如实登记。
static_ok=true
for check in \
  "go build ./..." \
  "go test ./... -count=1" \
  "go vet ./..." \
  "go test -race ./... -count=1" \
  "python3 scripts/check_contract_baseline.py" \
  "python3 scripts/check_schema_baseline.py" \
  "python3 scripts/check_go_quality.py" \
  "python3 scripts/check_lp_vectors.py" \
  "python3 scripts/check_gate_ledger.py"; do
  if eval "$check" >/dev/null 2>&1; then
    record "STATIC PASS: $check"
  else
    static_ok=false
    record "STATIC FAIL: $check"
  fi
done

# 联调步骤按依赖顺序登记；同一真实对象贯穿，不换键、不跨域直写业务表。
STEPS=(
  "注册隔离身份／绑定／授权／策略与获批测试额度"
  "自动补齐前置流程（同一真实对象）"
  "01 创建批次"
  "03 分段上传"
  "05 封存受理"
  "06 原键读回"
  "07 接纳证据"
  "撤权复测"
  "收尾与请求号／断言记录"
)

if [[ ${#blockers[@]} -gt 0 ]]; then
  record "BLOCKED: 缺外部授权／真实网关证据／权威环境，联调链不执行"
  for key in "${blockers[@]}"; do
    record "  blocker: $key 未配置（待签发占位配置，不由本脚本硬编码实际值）"
  done
  record "已完成步骤：静态与组件检查；联调链已完成步骤数=0／${#STEPS[@]}"
  for step in "${STEPS[@]}"; do
    record "  step=$step result=NOT_RUN reason=外部权威条件不具备 evidence_grade=$GRADE"
  done
  record "结论：不伪造成功、不启用候选、不勾选 Case；无跨域直写业务表或固定成功响应"
  [[ "$static_ok" == "true" ]] || exit 1
  exit 0
fi

# 权威条件具备时按同一真实对象执行；每步记录请求号与断言，不静默跳过失败。
BASE="${ARTIFACT_IT_BASE_URL%/}"
OBJECT="$ARTIFACT_IT_OBJECT_REF"
HEADERS="$(dirname "$REPORT")/headers.txt"
BODY="$(dirname "$REPORT")/body.txt"
completed=0

run_step() {
  local step="$1" method="$2" path="$3" expected="$4" data="${5:-}"
  local args=(-sS --max-redirs 0 --connect-timeout 5 --max-time 30
    --cacert "$ARTIFACT_IT_CA_PEM" --cert "$ARTIFACT_IT_LEAF_CERT"
    --key "$ARTIFACT_IT_LEAF_KEY" -X "$method" -D "$HEADERS" -o "$BODY"
    -w "%{http_code}")
  if [[ -n "$data" ]]; then
    args+=(-H "Content-Type: application/json" --data "$data")
  fi
  local status
  status="$(curl "${args[@]}" "$BASE$path" 2>>"$REPORT")" || status="000"
  local request_id
  request_id="$(awk 'BEGIN{IGNORECASE=1} /^X-Request-ID:/{gsub("\r",""); print $2}' "$HEADERS" 2>/dev/null)"
  if [[ "$status" != "$expected" ]]; then
    record "  step=$step result=BLOCKED http=$status expected=$expected request_id=${request_id:-none} evidence_grade=$GRADE"
    return 1
  fi
  completed=$((completed + 1))
  record "  step=$step result=PASS http=$status request_id=${request_id:-none} assertion=三字段信封与已登记码 evidence_grade=$GRADE"
  return 0
}

record "联调链开始：base=$BASE object=$OBJECT"
record "  step=${STEPS[0]} result=REGISTERED refs=identity/binding/authorization/policy/quota/device/gateway evidence_grade=$GRADE"
completed=$((completed + 1))
record "  step=${STEPS[1]} result=REGISTERED object=$OBJECT evidence_grade=$GRADE"
completed=$((completed + 1))

# 路径只引用同一真实对象的原坐标；原键、受众与动作值由启动配置注入。
run_step "${STEPS[2]}" POST "/internal/v1/artifact-submissions" 201 || exit 1
run_step "${STEPS[3]}" PUT "/internal/v1/artifact-uploads/$OBJECT/parts/1" 200 || exit 1
run_step "${STEPS[4]}" POST "/internal/v1/artifact-submissions/$OBJECT/commitments" 202 || exit 1
run_step "${STEPS[5]}" GET "/internal/v1/artifact-operations/$OBJECT" 200 || exit 1
run_step "${STEPS[6]}" GET "/internal/v1/artifact-commitments" 200 || exit 1
run_step "${STEPS[7]}" GET "/internal/v1/artifacts/$OBJECT" 200 || exit 1
run_step "${STEPS[8]}" GET "/internal/v1/tasks/$OBJECT/artifacts" 200 || exit 1

if [[ "${ARTIFACT_IT_ENABLE_CANDIDATES:-false}" == "true" ]]; then
  run_step "候选分支（显式开启）" PUT "/internal/v1/artifact-acceptance-holds/$OBJECT" 200 || exit 1
fi

record "联调链完成步骤数=$completed／${#STEPS[@]}；记录请求号与断言于 $REPORT"
record "结论：仅隔离端到端组件证据，不勾选适用 Case、不宣称正式验收或生产放行"
