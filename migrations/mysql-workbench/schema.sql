-- The complete current schema of the workbench database, which Computer,
-- Marketplace and Storage use: the database named by
-- WORKBENCH_MYSQL_DATABASE (talgent_workbench by default). It creates a
-- fresh database, with no historical data conversion, and repeats safely:
-- scripts/deploy/bootstrap-mysql.sh applies it to that database alone. Each
-- table names its owner, the bounded context or internal/pkg package that
-- alone maps it, and its role when it stores no aggregate. A change edits
-- this file and adds the statements that make it to a patch in patches/,
-- headed by its -- Intent:, -- Compatibility: and -- Reversal: comments.

-- Owner: computer
CREATE TABLE IF NOT EXISTS `computer` (
  `id` varchar(36) COLLATE utf8mb4_bin NOT NULL COMMENT 'Computer UUIDv7 identity; a Cloud''s is fixed by its cluster''s configuration',
  `kind` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'cloud or managed',
  `owner_id` varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Person owning a Managed Computer; empty for a Cloud, owned by the platform',
  `name` varchar(100) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'Display name',
  `capacity` json NOT NULL COMMENT 'Room its owner gives it: compute for a Cloud, Desks for a Managed Computer',
  `occupied` json NOT NULL COMMENT 'Room its occupied Desks hold; never above capacity',
  `admission_policy` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'reject or queue: what a full Computer answers a run',
  `waiting_line` json NOT NULL COMMENT 'Waiting Desks in arrival order, each with its demand',
  `reachable` tinyint(1) NOT NULL DEFAULT '1' COMMENT 'The platform reaches the Computer now',
  `unreachable_since` bigint NOT NULL DEFAULT '0' COMMENT 'When reach was lost in Unix milliseconds; zero while reachable',
  `talgent_computer_version` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'Talgent Computer release a Managed Computer reports',
  `claude_code_version` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'Claude Code release a Managed Computer reports',
  `claude_code_sandbox` tinyint(1) NOT NULL DEFAULT '0' COMMENT 'A Managed Computer reports that it can provide Claude Code''s sandbox',
  `credential_digest` varchar(64) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'SHA-256 hex digest of a Managed Computer''s current Computer Credential; empty for a Cloud',
  `credential_expires_at` bigint NOT NULL DEFAULT '0' COMMENT 'When that credential expires in Unix milliseconds',
  `pending_credential_digest` varchar(64) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'SHA-256 hex digest of the successor a rotation issued and its machine has not confirmed; empty when none',
  `pending_credential_expires_at` bigint NOT NULL DEFAULT '0' COMMENT 'When that successor expires in Unix milliseconds',
  `pending_credential_issued_at` bigint NOT NULL DEFAULT '0' COMMENT 'When that successor was issued in Unix milliseconds; it is reserved for its connection for a bounded time from then',
  `retired_credential_digest` varchar(64) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'SHA-256 hex digest of the credential a confirmed successor replaced; empty when none',
  `retired_credential_expires_at` bigint NOT NULL DEFAULT '0' COMMENT 'Until when that replaced credential stays valid in Unix milliseconds',
  `state` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'active or removed',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Optimistic aggregate version; serializes admissions',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Deletion time in Unix milliseconds; zero is active',
  PRIMARY KEY (`id`),
  KEY `idx_owner_id_deleted_at_created_at` (`owner_id`,`deleted_at`,`created_at`),
  KEY `idx_credential_digest` (`credential_digest`),
  KEY `idx_pending_credential_digest` (`pending_credential_digest`),
  KEY `idx_retired_credential_digest` (`retired_credential_digest`),
  KEY `idx_kind_state_id` (`kind`,`state`,`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Computer: one place Works run, with its room and admission rules';

-- Owner: computer
CREATE TABLE IF NOT EXISTS `computer_desk` (
  `id` varchar(36) COLLATE utf8mb4_bin NOT NULL COMMENT 'Desk UUID chosen by the admitting caller, one per run',
  `work_id` varchar(36) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Work the run belongs to',
  `computer_id` varchar(36) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Computer whose room it holds or waits for',
  `demand` json NOT NULL COMMENT 'Room the run needs, decided by its Computer',
  `state` varchar(16) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'waiting, occupied or vacated',
  `since` bigint NOT NULL DEFAULT '0' COMMENT 'When it began waiting or was seated in Unix milliseconds',
  `opened_at` bigint NOT NULL DEFAULT '0' COMMENT 'When its run was admitted in Unix milliseconds',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Optimistic aggregate version',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Deletion time in Unix milliseconds; zero is active',
  PRIMARY KEY (`id`),
  KEY `idx_state_opened_at_id` (`state`,`opened_at`,`id`),
  KEY `idx_computer_id_state` (`computer_id`,`state`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Desk: one run of one Work holding or waiting for room on its Computer';

-- Owner: marketplace
CREATE TABLE IF NOT EXISTS `marketplace_catalog_entry` (
  `id` varchar(36) COLLATE utf8mb4_bin NOT NULL COMMENT 'Staged entry identity',
  `generation` varchar(36) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Atomic publication generation',
  `source` varchar(128) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Source supplying this release',
  `slug` varchar(128) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Plugin logical identity',
  `release_id` varchar(36) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Immutable release locator',
  `selected` tinyint unsigned NOT NULL DEFAULT '0' COMMENT 'Selected complete source entry',
  `has_skill` tinyint unsigned NOT NULL DEFAULT '0' COMMENT 'Release declares Skills',
  `has_agent` tinyint unsigned NOT NULL DEFAULT '0' COMMENT 'Release declares Agents',
  `has_mcp` tinyint unsigned NOT NULL DEFAULT '0' COMMENT 'Release declares MCP components',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Storage revision',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Update Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Zero for retained publication',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_generation_source_slug` (`generation`,`source`,`slug`),
  KEY `idx_generation_selected_slug` (`generation`,`selected`,`slug`),
  KEY `idx_generation_selected_skill_slug` (`generation`,`selected`,`has_skill`,`slug`),
  KEY `idx_generation_selected_agent_slug` (`generation`,`selected`,`has_agent`,`slug`),
  KEY `idx_generation_selected_mcp_slug` (`generation`,`selected`,`has_mcp`,`slug`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin COMMENT='Staged complete source and selected release views';

-- Owner: marketplace
CREATE TABLE IF NOT EXISTS `marketplace_catalog_head` (
  `id` varchar(128) COLLATE utf8mb4_bin NOT NULL COMMENT 'Configured catalog name',
  `generation` varchar(36) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Visible complete generation',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Publication revision',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Update Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Zero for current catalog',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin COMMENT='Atomic catalog publication pointer';

-- Owner: marketplace
CREATE TABLE IF NOT EXISTS `marketplace_connector` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT 'Connector UUIDv7 identity',
  `owner_kind` tinyint unsigned NOT NULL DEFAULT '1' COMMENT '1 platform; 2 person; 3 Application',
  `owner_id` varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Owning person or Application; empty for the platform',
  `name` varchar(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Native MCP server name, unique per owner and fixed for life',
  `state` tinyint unsigned NOT NULL DEFAULT '1' COMMENT '1 private; 2 published; 3 withdrawn',
  `required` tinyint(1) NOT NULL DEFAULT '0' COMMENT 'Mandatory platform integration included in every Work',
  `description` varchar(1024) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'Catalog description',
  `category` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'Catalog browsing category',
  `icon_media_type` varchar(32) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'Icon image media type; empty without an icon',
  `icon` mediumblob COMMENT 'Icon image of at most 512 KiB',
  `icon_digest` varchar(32) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'Identifies the icon image for caching',
  `configuration` json NOT NULL COMMENT 'Native MCP configuration and declared Provider without issued credentials',
  `authentication` tinyint unsigned NOT NULL DEFAULT '0' COMMENT '1 Agent-owned Work identity; 2 personal Provider authorization; 3 none',
  `published_at` bigint NOT NULL DEFAULT '0' COMMENT 'Publication time of an owner Connector in Unix milliseconds; zero while private',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Optimistic row revision',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Deletion time in Unix milliseconds; zero means active',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_owner_name` (`owner_id`, `name`),
  KEY `idx_state` (`state`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Platform and owner-added Connectors';

-- Owner: marketplace
CREATE TABLE IF NOT EXISTS `marketplace_installed_connector` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT 'UUIDv7 identity of this installation incarnation',
  `owner_id` varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Owner: a person or an Application',
  `connector_id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL DEFAULT '' COMMENT 'Catalog Connector identity',
  `state` tinyint unsigned NOT NULL DEFAULT '1' COMMENT '1 enabled; 2 disabled',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Optimistic row version',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Zero for active rows; uninstall removes the row',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_owner_id_connector_id` (`owner_id`,`connector_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Owners'' installations of catalog Connectors';

-- Owner: marketplace
CREATE TABLE IF NOT EXISTS `marketplace_installed_plugin` (
  `id` varchar(36) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT 'UUIDv7 identity of this installation incarnation',
  `owner_id` varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Owner: a person or an Application',
  `slug` varchar(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Stable plugin slug',
  `state` tinyint unsigned NOT NULL DEFAULT '1' COMMENT '1 enabled; 2 disabled',
  `configuration` text COLLATE utf8mb4_unicode_ci NOT NULL COMMENT 'JSON typed manual values; no defaults',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Optimistic row version',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Zero for active rows; uninstall removes the row',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_owner_id_slug` (`owner_id`,`slug`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Owners'' independent plugin installations';

-- Owner: marketplace
CREATE TABLE IF NOT EXISTS `marketplace_plugin_release` (
  `id` varchar(36) COLLATE utf8mb4_bin NOT NULL COMMENT 'Storage locator, not release identity',
  `source` varchar(128) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Configured source identity',
  `slug` varchar(128) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Native Plugin name',
  `release_version` varchar(255) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Declared upstream version',
  `metadata` mediumtext COLLATE utf8mb4_bin NOT NULL COMMENT 'One immutable parsed release',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Storage revision',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Update Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Zero for retained publication',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_source_slug_release_version` (`source`,`slug`,`release_version`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin COMMENT='Immutable Plugin release metadata';

-- Owner: marketplace
CREATE TABLE IF NOT EXISTS `scm_provider_authorization` (
    `id` varchar(36) NOT NULL COMMENT 'Primary key ID, UUID format',
    `owner_id` varchar(64) NOT NULL DEFAULT '' COMMENT 'Owner of this provider authorization: a person or an Application',
    `provider` varchar(64) NOT NULL DEFAULT '' COMMENT 'Declared Provider name',
    `provider_account_id` varchar(128) NOT NULL DEFAULT '' COMMENT 'Provider account ID',
    `provider_login` varchar(128) NOT NULL DEFAULT '' COMMENT 'Provider login',
    `access_token_ciphertext` text NOT NULL COMMENT 'Encrypted provider user token ciphertext',
    `refresh_token_ciphertext` text NOT NULL COMMENT 'Encrypted provider refresh token ciphertext',
    `expires_at` bigint NOT NULL DEFAULT '0' COMMENT 'Token expiration timestamp in milliseconds',
    `refresh_token_expires_at` bigint NOT NULL DEFAULT '0' COMMENT 'Refresh token expiration timestamp in milliseconds',
    `status` varchar(32) NOT NULL DEFAULT 'active' COMMENT 'Provider authorization lifecycle status',
    `refresh_lease_id` varchar(64) NOT NULL DEFAULT '' COMMENT 'Current refresh lease owner ID',
    `refresh_lease_until` bigint NOT NULL DEFAULT '0' COMMENT 'Refresh lease expiration timestamp in milliseconds',
    `last_refreshed_at` bigint NOT NULL DEFAULT '0' COMMENT 'Last successful token refresh timestamp in milliseconds',
    `last_checked_at` bigint NOT NULL DEFAULT '0' COMMENT 'Last provider authorization check timestamp in milliseconds',
    `last_failure_code` varchar(128) NOT NULL DEFAULT '' COMMENT 'Stable provider authorization failure code',
    `last_failure_detail` varchar(512) NOT NULL DEFAULT '' COMMENT 'Provider authorization failure detail for operators',
    `access_scope_json` json DEFAULT NULL COMMENT 'Last observed accounts, repositories and permissions the authorization reaches',
    `access_scope_observed_at` bigint NOT NULL DEFAULT '0' COMMENT 'When the access scope was last observed, in milliseconds; 0 when never',
    `target_credentials_json` json DEFAULT NULL COMMENT 'Encrypted credentials obtained per Provider target, by target name, with their expiry',
    `credentials_expire_at` bigint NOT NULL DEFAULT '0' COMMENT 'Earliest expiry over the own and target credentials in milliseconds, for the renewal sweep',
    `version` int unsigned NOT NULL DEFAULT '0' COMMENT 'Optimistic lock version',
    `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation timestamp in milliseconds',
    `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Update timestamp in milliseconds',
    `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Soft delete timestamp in milliseconds',
    PRIMARY KEY (`id`),
    UNIQUE KEY `uniq_owner_provider` (`owner_id`, `provider`, `deleted_at`),
    KEY `idx_scope_observation` (`status`, `access_scope_observed_at`, `deleted_at`),
    KEY `idx_scope_installations` ((CAST(`access_scope_json`->'$.installation_ids' AS CHAR(32) ARRAY))),
    KEY `idx_owner_provider` (`owner_id`, `provider`, `deleted_at`),
    KEY `idx_refresh_candidates` (`status`, `credentials_expire_at`, `refresh_lease_until`, `deleted_at`),
    KEY `idx_provider_account` (`provider`, `provider_account_id`, `deleted_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='Provider authorizations';

-- Owner: storage
-- The Directory aggregate, found by its owner and name; the version column
-- serializes its changes.
CREATE TABLE IF NOT EXISTS `storage_directory` (
  `id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'Directory UUIDv7 identity, given when it is first opened',
  `owner_key` varchar(255) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'Directory owner as one path element of the published layout: condition=value facts in condition order, percent-encoded',
  `name` varchar(255) COLLATE utf8mb4_bin NOT NULL COMMENT 'Directory name within its owner',
  `backend` varchar(16) NOT NULL DEFAULT '' COMMENT 'Backend fixed at first allocation: nas|juicefs',
  `lifetime` varchar(16) NOT NULL DEFAULT '' COMMENT 'Lifetime fixed at first allocation: work|permanent',
  `state` varchar(16) NOT NULL DEFAULT '' COMMENT 'Lifecycle: allocating|allocated|reclaimed',
  `space_token` varchar(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'Credential every file command and content replacement presents',
  `granted_read_write` tinyint unsigned NOT NULL DEFAULT '0' COMMENT '1 once a read-write Mount Grant was issued, never cleared; such a Directory is never mapped',
  `work_id` varchar(255) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Value of the owner''s work fact, empty when it names no Work; selects a Work''s Directories for reclamation',
  `version` int unsigned NOT NULL DEFAULT '0' COMMENT 'Optimistic lock version serializing the Directory changes',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Opening timestamp (ms)',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Update timestamp (ms)',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Soft delete timestamp (ms), 0 = not deleted',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_space_token` (`space_token`),
  UNIQUE KEY `uniq_owner_key_name` (`owner_key`, `name`),
  KEY `idx_work_id_lifetime_deleted_at` (`work_id`, `lifetime`, `deleted_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Storage Directory: the Aggregate of one owner''s space under a name';

-- Owner: storage
-- Role: child
-- The Share Links of a Storage Directory, saved with it.
CREATE TABLE IF NOT EXISTS `storage_share_link` (
  `token` varchar(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'Unguessable Share Link token',
  `owner_key` varchar(255) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'Owner of the Directory holding the link',
  `directory_name` varchar(255) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Name of the Directory holding the link',
  `file_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'File ID of the file the link reaches, kept with the file as an extended attribute',
  `created_by` varchar(64) NOT NULL DEFAULT '' COMMENT 'Person who created the link; empty when an Application did',
  `created_by_application` varchar(64) NOT NULL DEFAULT '' COMMENT 'Application that created the link; empty when a person did',
  `state` varchar(16) NOT NULL DEFAULT '' COMMENT 'Lifecycle: active|revoked',
  `version` int unsigned NOT NULL DEFAULT '0' COMMENT 'Row version',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation timestamp (ms)',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Update timestamp (ms)',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Soft delete timestamp (ms), 0 = not deleted',
  PRIMARY KEY (`token`),
  KEY `idx_directory_deleted_at_created_at` (`owner_key`, `directory_name`, `deleted_at`, `created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Share Links of Storage Directories';

-- Owner: storage
-- Role: child
-- The Directory Mappings of a Storage Directory, saved with it.
CREATE TABLE IF NOT EXISTS `storage_directory_mapping` (
  `path` varchar(512) COLLATE utf8mb4_bin NOT NULL COMMENT 'Mapped path in the Mapped View, chosen by the caller; no other mapping is at, inside or above it',
  `owner_key` varchar(255) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'Owner of the mapped Directory',
  `directory_name` varchar(255) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Name of the mapped Directory',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Mapping timestamp (ms)',
  PRIMARY KEY (`path`),
  KEY `idx_directory` (`owner_key`, `directory_name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Directory Mappings of Storage Directories into the Mapped View; a row is removed when its mapping ends';

-- Owner: marketplace
-- Current deferred Marketplace synchronization; publication identity is unchanged.
CREATE TABLE IF NOT EXISTS `marketplace_sync_run` (
  `id` varchar(36) NOT NULL COMMENT 'UUIDv7 operation identity',
  `slot` varchar(32) NOT NULL COMMENT 'Unique platform synchronization slot',
  `status` tinyint unsigned NOT NULL COMMENT '1 queued, 2 running, 3 succeeded, 4 partial failure, 5 failed, 6 timed out',
  `force_refresh` tinyint unsigned NOT NULL DEFAULT 0 COMMENT 'Reacquire unchanged upstream packages',
  `deadline` bigint NOT NULL COMMENT 'Last acceptable execution time in Unix milliseconds',
  `finished_at` bigint NOT NULL DEFAULT 0 COMMENT 'Completion time in Unix milliseconds',
  `failures` json NOT NULL COMMENT 'Safe failed source and plugin names',
  `version` int unsigned NOT NULL DEFAULT 1 COMMENT 'Stored row version',
  `created_at` bigint NOT NULL DEFAULT 0 COMMENT 'Acceptance time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT 0 COMMENT 'Last update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT 0 COMMENT 'Deletion time; zero means active',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_slot` (`slot`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Latest platform synchronization operation';

-- Each context's own records: the Outbox records of its must-run handlers
-- and the Inbox records of the messages its handlers applied. Each is
-- <context>_outbox_records or <context>_inbox_records, in its context's own
-- database, so contexts sharing a database never read each other's. The
-- statements are the go-jimu contrib xorm stores' own Schema(), unchanged;
-- internal/pkg/records_schema_test.go keeps them equal.
-- Owner: eventbus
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

-- Owner: eventbus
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

-- Owner: eventbus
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
