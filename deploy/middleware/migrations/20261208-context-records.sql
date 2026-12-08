-- Gives every context its own records in its own database: the Outbox
-- records through which it now publishes its Integration Messages, at least
-- once, the Inbox records of the messages Agent applied, and the idempotency
-- records of the Account and Storage commands that carry an idempotency key.
-- Each table is named for its context, so contexts that share a database
-- never read each other's records. The statements repeat their definition in
-- 001_workbench.sql, the go-jimu contrib xorm stores' own Schema(), unchanged.
--
-- Run it against each of ACCOUNT_MYSQL_DATABASE, AGENT_MYSQL_DATABASE and
-- WORKBENCH_MYSQL_DATABASE, once, before the controlplane of this release
-- starts: that controlplane writes an Outbox record in the transaction of
-- every change that publishes a message, and fails the change without its
-- table; an earlier one ignores the tables. Every statement repeats safely.
-- Rollback: roll back the controlplane image; the tables may stay, an earlier
-- controlplane never reads them. Messages still pending in an Outbox are then
-- not published: let the Relay drain them (no row with status 1 left) before
-- rolling back.

CREATE TABLE IF NOT EXISTS `account_outbox_records` (
  id              VARCHAR(64)  NOT NULL,
  handler         VARCHAR(191) NOT NULL,
  events          LONGTEXT     NOT NULL,
  event_count     INT          NOT NULL,
  progress        INT          NOT NULL,
  status          TINYINT      NOT NULL,
  attempts        INT          NOT NULL,
  lease_owner     VARCHAR(191) NOT NULL,
  lease_until     BIGINT       NOT NULL,
  next_attempt_at BIGINT       NOT NULL,
  last_error      MEDIUMTEXT   NOT NULL,
  trace           TEXT         NOT NULL,
  created_at      BIGINT       NOT NULL,
  updated_at      BIGINT       NOT NULL,
  PRIMARY KEY (id),
  KEY idx_due (status, handler, next_attempt_at, lease_until, created_at),
  KEY idx_counts (status, handler, created_at),
  KEY idx_created (status, created_at),
  KEY idx_updated (status, updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS `agent_outbox_records` (
  id              VARCHAR(64)  NOT NULL,
  handler         VARCHAR(191) NOT NULL,
  events          LONGTEXT     NOT NULL,
  event_count     INT          NOT NULL,
  progress        INT          NOT NULL,
  status          TINYINT      NOT NULL,
  attempts        INT          NOT NULL,
  lease_owner     VARCHAR(191) NOT NULL,
  lease_until     BIGINT       NOT NULL,
  next_attempt_at BIGINT       NOT NULL,
  last_error      MEDIUMTEXT   NOT NULL,
  trace           TEXT         NOT NULL,
  created_at      BIGINT       NOT NULL,
  updated_at      BIGINT       NOT NULL,
  PRIMARY KEY (id),
  KEY idx_due (status, handler, next_attempt_at, lease_until, created_at),
  KEY idx_counts (status, handler, created_at),
  KEY idx_created (status, created_at),
  KEY idx_updated (status, updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS `computer_outbox_records` (
  id              VARCHAR(64)  NOT NULL,
  handler         VARCHAR(191) NOT NULL,
  events          LONGTEXT     NOT NULL,
  event_count     INT          NOT NULL,
  progress        INT          NOT NULL,
  status          TINYINT      NOT NULL,
  attempts        INT          NOT NULL,
  lease_owner     VARCHAR(191) NOT NULL,
  lease_until     BIGINT       NOT NULL,
  next_attempt_at BIGINT       NOT NULL,
  last_error      MEDIUMTEXT   NOT NULL,
  trace           TEXT         NOT NULL,
  created_at      BIGINT       NOT NULL,
  updated_at      BIGINT       NOT NULL,
  PRIMARY KEY (id),
  KEY idx_due (status, handler, next_attempt_at, lease_until, created_at),
  KEY idx_counts (status, handler, created_at),
  KEY idx_created (status, created_at),
  KEY idx_updated (status, updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS `marketplace_outbox_records` (
  id              VARCHAR(64)  NOT NULL,
  handler         VARCHAR(191) NOT NULL,
  events          LONGTEXT     NOT NULL,
  event_count     INT          NOT NULL,
  progress        INT          NOT NULL,
  status          TINYINT      NOT NULL,
  attempts        INT          NOT NULL,
  lease_owner     VARCHAR(191) NOT NULL,
  lease_until     BIGINT       NOT NULL,
  next_attempt_at BIGINT       NOT NULL,
  last_error      MEDIUMTEXT   NOT NULL,
  trace           TEXT         NOT NULL,
  created_at      BIGINT       NOT NULL,
  updated_at      BIGINT       NOT NULL,
  PRIMARY KEY (id),
  KEY idx_due (status, handler, next_attempt_at, lease_until, created_at),
  KEY idx_counts (status, handler, created_at),
  KEY idx_created (status, created_at),
  KEY idx_updated (status, updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS `storage_outbox_records` (
  id              VARCHAR(64)  NOT NULL,
  handler         VARCHAR(191) NOT NULL,
  events          LONGTEXT     NOT NULL,
  event_count     INT          NOT NULL,
  progress        INT          NOT NULL,
  status          TINYINT      NOT NULL,
  attempts        INT          NOT NULL,
  lease_owner     VARCHAR(191) NOT NULL,
  lease_until     BIGINT       NOT NULL,
  next_attempt_at BIGINT       NOT NULL,
  last_error      MEDIUMTEXT   NOT NULL,
  trace           TEXT         NOT NULL,
  created_at      BIGINT       NOT NULL,
  updated_at      BIGINT       NOT NULL,
  PRIMARY KEY (id),
  KEY idx_due (status, handler, next_attempt_at, lease_until, created_at),
  KEY idx_counts (status, handler, created_at),
  KEY idx_created (status, created_at),
  KEY idx_updated (status, updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS `agent_inbox_records` (
  consumer     VARCHAR(191) NOT NULL,
  message_id   VARCHAR(191) NOT NULL,
  processed_at BIGINT       NOT NULL,
  PRIMARY KEY (consumer, message_id),
  KEY idx_processed_at (processed_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS `account_idempotency_records` (
  scope       VARCHAR(191) NOT NULL,
  idem_key    VARCHAR(191) NOT NULL,
  fingerprint VARCHAR(128) NOT NULL,
  status      TINYINT      NOT NULL,
  response    LONGBLOB,
  owner       VARCHAR(191) NOT NULL,
  attempt     INT          NOT NULL,
  lease_until BIGINT       NOT NULL,
  created_at  BIGINT       NOT NULL,
  updated_at  BIGINT       NOT NULL,
  expires_at  BIGINT       NOT NULL,
  PRIMARY KEY (scope, idem_key),
  KEY idx_expires_at (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS `storage_idempotency_records` (
  scope       VARCHAR(191) NOT NULL,
  idem_key    VARCHAR(191) NOT NULL,
  fingerprint VARCHAR(128) NOT NULL,
  status      TINYINT      NOT NULL,
  response    LONGBLOB,
  owner       VARCHAR(191) NOT NULL,
  attempt     INT          NOT NULL,
  lease_until BIGINT       NOT NULL,
  created_at  BIGINT       NOT NULL,
  updated_at  BIGINT       NOT NULL,
  expires_at  BIGINT       NOT NULL,
  PRIMARY KEY (scope, idem_key),
  KEY idx_expires_at (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;
