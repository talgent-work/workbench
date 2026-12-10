-- The complete current schema of the account database, which Account uses:
-- the database named by ACCOUNT_MYSQL_DATABASE (talgent_account by default).
-- It creates a fresh database, with no historical data conversion, and
-- repeats safely: scripts/deploy/bootstrap-mysql.sh applies it to that
-- database alone. Each table names its owner, the bounded context or
-- internal/pkg package that alone maps it, and its role when it stores no
-- aggregate. A change edits this file and adds the statements that make it
-- to a patch in patches/, headed by its -- Intent:, -- Compatibility:
-- and -- Reversal: comments.

-- The username ngram index must keep every pair of characters: the default
-- InnoDB stopwords ("to", "at", "in" ...) would drop bigrams such as "to"
-- from logins like "octo". The setting applies when the index is built.
SET SESSION innodb_ft_enable_stopword = OFF;

-- Owner: account
CREATE TABLE IF NOT EXISTS `account` (
  `id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'Account UUIDv7 identity; stored by every context as user_id',
  `github_user_id` bigint NOT NULL DEFAULT '0' COMMENT 'GitHub Binding: the GitHub user id the Account was created from',
  `username` varchar(39) NOT NULL DEFAULT '' COMMENT 'GitHub login as last reported; the User Directory search handle',
  `username_search` varchar(40) GENERATED ALWAYS AS (concat(replace(`username`,'-',''),'0')) STORED NOT NULL COMMENT 'Username without hyphens plus a sentinel, so every character starts an indexed bigram for containment search',
  `email` varchar(254) NOT NULL DEFAULT '' COMMENT 'Verified primary GitHub email as last reported',
  `display_name` varchar(255) NOT NULL DEFAULT '' COMMENT 'GitHub display name as last reported',
  `avatar_url` varchar(2048) NOT NULL DEFAULT '' COMMENT 'GitHub avatar URL as last reported',
  `last_signed_in_at` bigint NOT NULL DEFAULT '0' COMMENT 'Last completed GitHub sign-in in Unix milliseconds',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Optimistic aggregate version',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Account creation time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Last update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Deletion time in Unix milliseconds; 0 means active',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_github_user_id` (`github_user_id`),
  FULLTEXT KEY `idx_username_search_ngram` (`username_search`) WITH PARSER ngram COMMENT 'User Directory containment search; bounds the candidates a LIKE on username then confirms'
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Account aggregate: one person on the platform';

-- Owner: account
-- The Agent Account aggregate, identified by its Work (work_id) and only
-- ever inserted: it needs no id column of its own.
CREATE TABLE IF NOT EXISTS `agent_account` (
  `work_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'The Work whose Agent this is; the subject of every agent Identity Token for it',
  `work_caller_kind` varchar(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL COMMENT 'Kind of the Work Caller in whose name the Work was started',
  `work_caller_id` varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL COMMENT 'Identity of the Work Caller within its kind',
  `work_key_kind` varchar(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Kind of the Work''s Work Key; empty for a Work without one',
  `work_key_id` varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Identity of the Work''s Work Key; empty for a Work without one',
  `file_home_kind` varchar(32) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Kind of the Work''s File Home; empty for a Work without one',
  `file_home_id` varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT 'Identity of the Work''s File Home; empty for a Work without one',
  `agent_id` varchar(255) NOT NULL DEFAULT '' COMMENT 'The Work''s AgentDefinition',
  `purpose` varchar(255) NOT NULL DEFAULT '' COMMENT 'The purpose of the Work''s AgentDefinition',
  `represented_user_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'Account id of the person the Agent represents; empty for an Agent representing no one',
  `application_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'The Application that owns the Work; empty for a Work no Application owns',
  `work_labels` json NOT NULL DEFAULT (json_object()) COMMENT 'The Work''s Work Labels as a key to value object; empty for a Work without labels',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Stored row version; the facts never change',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'First Identity Token request in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Last update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Deletion time in Unix milliseconds; 0 means active',
  PRIMARY KEY (`work_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Agent Account aggregate: the identity of one Work''s Agent, holding no secret';

-- Owner: account
CREATE TABLE IF NOT EXISTS `application` (
  `id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'Application UUIDv7 identity; its OAuth client id and the subject of its Identity Tokens',
  `owner_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'Account id of the Application Owner, the person who registered it; never changes',
  `name` varchar(255) NOT NULL DEFAULT '' COMMENT 'Name its Application Owner manages it by, 1 to 60 characters',
  `state` tinyint unsigned NOT NULL DEFAULT '1' COMMENT '1 active, 2 removed (terminal)',
  `registered_at` bigint NOT NULL DEFAULT '0' COMMENT 'Registration time in Unix milliseconds',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Optimistic aggregate version',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Last update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Deletion time in Unix milliseconds; 0 means active',
  PRIMARY KEY (`id`),
  KEY `idx_owner_registered` (`owner_id`,`registered_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Application aggregate: a third-party program that calls the platform as itself';

-- Owner: account
CREATE TABLE IF NOT EXISTS `application_client_secret` (
  `id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'Client Secret UUIDv7 identity',
  `application_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'Owning Application',
  `secret_digest` varchar(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'SHA-256 hex digest of the secret; the secret itself is never stored',
  `hint` varchar(8) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'Last characters of the secret, so its owner can tell secrets apart',
  `state` tinyint unsigned NOT NULL DEFAULT '1' COMMENT '1 current, 2 overlapping, 3 ended (terminal)',
  `issued_at` bigint NOT NULL DEFAULT '0' COMMENT 'Issue time in Unix milliseconds',
  `overlap_ends_at` bigint NOT NULL DEFAULT '0' COMMENT 'When an overlapping secret stops matching, in Unix milliseconds; 0 otherwise',
  `last_used_at` bigint NOT NULL DEFAULT '0' COMMENT 'When the secret last obtained a token, in Unix milliseconds; 0 for never',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Stored row version; changes with its Application',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Creation time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Last update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Deletion time in Unix milliseconds; 0 means active',
  PRIMARY KEY (`id`),
  KEY `idx_application_id` (`application_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Client Secrets of an Application, owned by its aggregate';

-- Owner: account
CREATE TABLE IF NOT EXISTS `login_session` (
  `id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'Login Session UUIDv7 identity; the sid claim',
  `account_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'Account signed in',
  `refresh_digest` varchar(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'SHA-256 hex digest of the current refresh secret',
  `expires_at` bigint NOT NULL DEFAULT '0' COMMENT 'Sliding expiry in Unix milliseconds',
  `absolute_expires_at` bigint NOT NULL DEFAULT '0' COMMENT 'Hard expiry from the sign-in in Unix milliseconds',
  `revoked_at` bigint NOT NULL DEFAULT '0' COMMENT 'Logout or reuse revocation time in Unix milliseconds; 0 means active',
  `last_seen_at` bigint NOT NULL DEFAULT '0' COMMENT 'Last issue or refresh time in Unix milliseconds',
  `user_agent` varchar(512) NOT NULL DEFAULT '' COMMENT 'Client that signed in',
  `replay_digest` varchar(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'SHA-256 hex digest of the refresh secret the last Refresh replaced; empty when nothing replays',
  `replay_secret` varbinary(128) NOT NULL DEFAULT '' COMMENT 'AES-256-GCM nonce and ciphertext of the secret that replaced it, under a key derived from the Account master key',
  `replay_ends_at` bigint NOT NULL DEFAULT '0' COMMENT 'End of the replay window in Unix milliseconds',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Optimistic aggregate version',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Sign-in time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Last update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Deletion time in Unix milliseconds; 0 means active',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_refresh_digest` (`refresh_digest`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Login Session aggregate: one sign-in on one device';

-- Owner: account
CREATE TABLE IF NOT EXISTS `login_session_replaced_secret` (
  `id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'UUIDv7 row identity',
  `session_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'Owning Login Session',
  `refresh_digest` varchar(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'SHA-256 hex digest of a refresh secret the session replaced; presenting it again is reuse',
  `expires_at` bigint NOT NULL DEFAULT '0' COMMENT 'Owning session absolute expiry in Unix milliseconds; the row is forgotten after it',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Stored row version; rows are append-only',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Replacement time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Last update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Deletion time in Unix milliseconds; 0 means active',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_refresh_digest` (`refresh_digest`),
  KEY `idx_expires_at` (`expires_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Refresh secrets a Login Session replaced, for reuse detection';

-- Owner: account
CREATE TABLE IF NOT EXISTS `signing_key` (
  `id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'UUIDv7 identity; the JWS kid',
  `generation` int unsigned NOT NULL DEFAULT '0' COMMENT 'Rotation sequence; unique so concurrent replicas provision one successor',
  `algorithm` varchar(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'JWS algorithm, ES256',
  `public_jwk` text NOT NULL COMMENT 'Public key as a JWK JSON document',
  `sealed_private_key` varbinary(1024) NOT NULL COMMENT 'AES-256-GCM nonce and ciphertext of the PKCS#8 private key under the Account master key',
  `activates_at` bigint NOT NULL DEFAULT '0' COMMENT 'When the key starts signing in Unix milliseconds; published before',
  `retires_at` bigint NOT NULL DEFAULT '0' COMMENT 'When the key leaves the published set in Unix milliseconds; 0 until a successor exists',
  `version` int unsigned NOT NULL DEFAULT '1' COMMENT 'Stored row version',
  `created_at` bigint NOT NULL DEFAULT '0' COMMENT 'Provisioning time in Unix milliseconds',
  `updated_at` bigint NOT NULL DEFAULT '0' COMMENT 'Last update time in Unix milliseconds',
  `deleted_at` bigint NOT NULL DEFAULT '0' COMMENT 'Deletion time in Unix milliseconds; 0 means active',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uniq_generation` (`generation`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='Identity Token signing keys shared by every controlplane replica';

-- Each context's own records: the Outbox records of its must-run handlers
-- and the Inbox records of the messages its handlers applied. Each is
-- <context>_outbox_records or <context>_inbox_records, in its context's own
-- database, so contexts sharing a database never read each other's. The
-- statements are the go-jimu contrib xorm stores' own Schema(), unchanged;
-- internal/pkg/records_schema_test.go keeps them equal.
-- Owner: eventbus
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
