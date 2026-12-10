-- Intent: give the aggregate table storage_directory the key column `id`
-- every aggregate table has, in WORKBENCH_MYSQL_DATABASE, the only database
-- to run it against. Each existing Directory gets an id from MySQL's UUID(),
-- a UUIDv1 string: those rows were opened before this release, and nothing
-- reads an id's version or order. Every Directory opened from this release
-- on gets a UUIDv7 from the controlplane. `id` becomes the primary key, and
-- owner_key with name, the former primary key, stay unique as
-- uniq_owner_key_name, through which Storage still finds a Directory. The
-- resulting table is its definition in schema.sql.
-- Compatibility: run it once, together with the release: stop the
-- controlplane of the earlier release, run this, then start the controlplane
-- of this release. An earlier controlplane fails to open a new Directory once
-- `id` exists, as it inserts none; this release's fails to open one before.
-- The statements run in order and do not repeat: a second run fails on the
-- existing `id` and changes nothing. MySQL commits each ALTER TABLE on its
-- own: if a later statement fails, fix its cause and run the statements from
-- that one on.
-- Reversal: stop the controlplane of this release, run
--   ALTER TABLE `storage_directory`
--     DROP PRIMARY KEY,
--     DROP INDEX `uniq_owner_key_name`,
--     DROP COLUMN `id`,
--     ADD PRIMARY KEY (`owner_key`, `name`);
-- then start the controlplane of the earlier release.

ALTER TABLE `storage_directory`
  ADD COLUMN `id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT 'Directory UUIDv7 identity, given when it is first opened' FIRST;

UPDATE `storage_directory` SET `id` = UUID() WHERE `id` = '';

ALTER TABLE `storage_directory`
  MODIFY COLUMN `id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT 'Directory UUIDv7 identity, given when it is first opened',
  DROP PRIMARY KEY,
  ADD PRIMARY KEY (`id`),
  ADD UNIQUE KEY `uniq_owner_key_name` (`owner_key`, `name`);
