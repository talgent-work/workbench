#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# Each ClickHouse database's schema, migrations/clickhouse-<database>/schema.sql,
# unless CLICKHOUSE_MIGRATION_SQL names the one file to apply instead.
if [[ -n "${CLICKHOUSE_MIGRATION_SQL:-}" ]]; then
  SQL_FILES=("${CLICKHOUSE_MIGRATION_SQL}")
else
  SQL_FILES=("${ROOT_DIR}"/migrations/clickhouse-*/schema.sql)
fi
# The local middleware's address by default; a deployment's comes from its
# environment (scripts/deploy/lib/environment.sh).
CLICKHOUSE_ADDR="${CLICKHOUSE_ADDR:-127.0.0.1:9000}"
CLICKHOUSE_HOST="${CLICKHOUSE_ADDR%:*}"
CLICKHOUSE_PORT="${CLICKHOUSE_ADDR##*:}"
CLICKHOUSE_MIGRATION_USER="${CLICKHOUSE_MIGRATION_USER:-default}"
CLICKHOUSE_MIGRATION_PASSWORD="${CLICKHOUSE_MIGRATION_PASSWORD:-}"
CLICKHOUSE_CONTAINER="${CLICKHOUSE_CONTAINER:-}"

for sql_file in "${SQL_FILES[@]}"; do
  if [[ ! -r "${sql_file}" ]]; then
    echo "missing readable ClickHouse migration: ${sql_file}" >&2
    exit 1
  fi
done

# client DATABASE runs clickhouse-client in DATABASE with its other
# arguments, reading stdin.
if [[ -n "${CLICKHOUSE_CONTAINER}" ]]; then
  via="container ${CLICKHOUSE_CONTAINER}"
  client() {
    local database="$1"
    shift
    docker exec -i "${CLICKHOUSE_CONTAINER}" clickhouse-client \
      --user "${CLICKHOUSE_MIGRATION_USER}" \
      --password "${CLICKHOUSE_MIGRATION_PASSWORD}" \
      --database "${database}" "$@"
  }
elif command -v clickhouse-client >/dev/null 2>&1; then
  via="${CLICKHOUSE_HOST}:${CLICKHOUSE_PORT}"
  client() {
    local database="$1"
    shift
    clickhouse-client \
      --host="${CLICKHOUSE_HOST}" \
      --port="${CLICKHOUSE_PORT}" \
      --user="${CLICKHOUSE_MIGRATION_USER}" \
      --password="${CLICKHOUSE_MIGRATION_PASSWORD}" \
      --database="${database}" "$@"
  }
else
  echo "clickhouse-client not found" >&2
  echo "set CLICKHOUSE_CONTAINER=<container> or install clickhouse-client" >&2
  exit 1
fi

# Each schema creates its database and names every object it touches.
for sql_file in "${SQL_FILES[@]}"; do
  echo "apply ClickHouse schema ${sql_file#"${ROOT_DIR}"/} via ${via}"
  client default --multiquery < "${sql_file}"
done
