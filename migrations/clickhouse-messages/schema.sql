-- The ClickHouse database talgent_messages, the message log of every Work.
-- scripts/deploy/bootstrap-clickhouse.sh creates it, and the dispatcher
-- creates its table, unified_message, at startup
-- (internal/business/dispatcher/infrastructure/unifiedmessagelog).
CREATE DATABASE IF NOT EXISTS talgent_messages;
