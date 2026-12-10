#!/usr/bin/env bash
# Creates the Workbench's MySQL databases, each with its own current schema,
# migrations/mysql-<database>/schema.sql. The database names default to the core's
# own; a deployment maps them in its environment
# (scripts/deploy/lib/environment.sh).
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=lib/mysql.sh
source "${ROOT_DIR}/scripts/deploy/lib/mysql.sh"

apply_mysql_schema mysql-account/schema.sql "${ACCOUNT_MYSQL_DATABASE:-talgent_account}"
apply_mysql_schema mysql-agent/schema.sql "${AGENT_MYSQL_DATABASE:-talgent_agent}"
apply_mysql_schema mysql-workbench/schema.sql "${WORKBENCH_MYSQL_DATABASE:-talgent_workbench}"
