#!/usr/bin/env bash
# 隔离 PostgreSQL 空库夹具：本机临时实例 + 同一份 schema.sql + 运行时 SQL 正反例，结束即清理。
# 不执行正式空库初始化、回填、角色重授或 DDL 正文改写；只作隔离组件证据，不作门禁提级。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(cd "$ROOT/.." && pwd)/.tmp-artifact-pgfixture"
PORT="${ARTIFACT_FIXTURE_PORT:-55444}"
DB="artifact_fixture"

for tool in initdb pg_ctl psql createdb go; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "阻塞：缺少隔离夹具工具 $tool，精确登记后退出" >&2
    exit 1
  fi
done

cleanup() {
  if [ -f "$WORK/data/postmaster.pid" ]; then
    pg_ctl -D "$WORK/data" -m immediate stop >/dev/null 2>&1 || true
  fi
  python3 -c 'import shutil,sys; shutil.rmtree(sys.argv[1], ignore_errors=True)' "$WORK"
}
trap cleanup EXIT

python3 -c 'import shutil,sys; shutil.rmtree(sys.argv[1], ignore_errors=True)' "$WORK"
mkdir -p "$WORK/socket"
initdb -D "$WORK/data" -U postgres --no-locale --encoding=UTF8 -A trust >"$WORK/initdb.log" 2>&1
pg_ctl -D "$WORK/data" -l "$WORK/server.log" \
  -o "-k $WORK/socket -p $PORT -c listen_addresses=''" start >"$WORK/start.log" 2>&1
createdb -h "$WORK/socket" -p "$PORT" -U postgres "$DB"
psql -X -q -v ON_ERROR_STOP=1 -h "$WORK/socket" -p "$PORT" -U postgres -d "$DB" \
  -f "$ROOT/database/artifact/schema.sql" >"$WORK/load.log" 2>&1
echo "隔离空库已加载同一份 database/artifact/schema.sql（评审稿，非冻结）"

cd "$ROOT"
ARTIFACT_TEST_DSN="host=$WORK/socket port=$PORT user=postgres dbname=$DB sslmode=disable" \
  go test ./internal/infrastructure/postgres -run '^TestFixture' -count=1 -v
echo "隔离空库正反例通过；作用域／不变量例逐例回滚，内容分支端到端例随一次性临时实例销毁"
