-- Intent: name the key column of the aggregate table agent_account `id`, the
-- name every aggregate table gives its key, in ACCOUNT_MYSQL_DATABASE, the
-- only database to run it against. The column keeps its values, the Work's
-- id, its type and its place as the primary key; only its name and comment
-- change, to their definition in schema.sql.
-- Compatibility: run it once, together with the release: stop the
-- controlplane of the earlier release, run this, then start the controlplane
-- of this release. An earlier controlplane reads and writes work_id and fails
-- on the renamed column; this release's fails on the old one. The statement
-- does not repeat: a second run fails on the missing work_id and changes
-- nothing.
-- Reversal: stop the controlplane of this release, run
--   ALTER TABLE `agent_account`
--     CHANGE COLUMN `id` `work_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'The Work whose Agent this is; the subject of every agent Identity Token for it';
-- then start the controlplane of the earlier release.

ALTER TABLE `agent_account`
  CHANGE COLUMN `work_id` `id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'Id of the Work whose Agent this is; the subject of every agent Identity Token for it';
