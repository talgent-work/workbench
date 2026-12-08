# Release notes

What an operator must do when upgrading to a release, newest first, each release named by its
change. A release not listed here needs nothing beyond
[deploying it](self-hosting.md#9-operations). Each release's full list of changes is on its
GitHub release page.

## The release that gives every context its own Outbox and Inbox records

Apply each context's records to its own database:
[`20261208-context-records-account.sql`](../deploy/middleware/migrations/20261208-context-records-account.sql)
to the database named by `ACCOUNT_MYSQL_DATABASE`,
[`20261208-context-records-agent.sql`](../deploy/middleware/migrations/20261208-context-records-agent.sql)
to `AGENT_MYSQL_DATABASE`, and
[`20261208-context-records-workbench.sql`](../deploy/middleware/migrations/20261208-context-records-workbench.sql)
to `WORKBENCH_MYSQL_DATABASE`. Then deploy `controlplane` of this release; an earlier `controlplane`
keeps running against the new tables. The optional `outbox` and `inbox` sections of
the controlplane configuration set their policies; every field left out takes its default. The
Outbox owner defaults to the hostname, the pod name in Kubernetes.

Every Integration Message now commits with the change it reports and is published until Kafka
accepts it, so a broker outage delays a message and no longer loses it; consumers already
deduplicate the repeats by the payload's `event_id`, now the same on every retry. Every reaction to
a Domain Event runs the same way, after commit, until it succeeds. A message's time is now when its
fact occurred, not when it was sent. A rollback leaves the tables; let each context's Relay drain
its records (no row left with `status` 1 in any `*_outbox_records` table) before rolling back, since
an earlier `controlplane` never publishes them.

A consumed message whose handling fails for a reason a retry may heal is now handled again until it
succeeds, holding up its partition, instead of being dropped after three attempts; one that no retry
can change is dropped at once and logged at Error as `messagebus message dropped`. Alert on that
log, and on a consumer group's lag that keeps growing. The `.retry` and `.dlq` topics
`scripts/deploy/bootstrap-kafka.sh` created are no longer used; delete them once this release runs.

Marketplace's credential renewal and access-scope tasks now always run on the `scm-maintenance`
queue: `marketplace.connections.maintenance.queue-name` is no longer read, so a deployment that set
it to another queue must list `scm-maintenance` in `marketplace-taskqueue.queue-names`. Those tasks
now carry protobuf payloads; the ones still queued by an earlier `controlplane` run as before.

## The release that gives a person's Works their Personal Variables

Apply
[`20261128-personal-variables.sql`](../deploy/middleware/migrations/20261128-personal-variables.sql)
to the database named by `AGENT_MYSQL_DATABASE`, then deploy this release; the script creates the
table `agent_personal_variable_set` and the new columns, and an earlier `controlplane` keeps
running against them. Its `apply.sh` creates, once and never replacing it, the Secret
`agent-personal-variable-key`, the Agent key that seals Personal Variables. A deployment that
manages its own Secrets creates that Secret with key `key`, 32 random bytes base64-encoded, before
deploying; `controlplane` does not start without it. A person now keeps Personal Variables on
Profile and chooses, when starting a Work, which of them it enables, all by default; every start of
a Work their Agent does for them gives its Harness the current values of those it enabled, in place
of platform variables of the same name. Works created before this release enable none. On a Managed
Computer this takes this release's Talgent Computer, to which machines upgrade on connecting: a
machine still on an earlier one never starts the Harness of a run with Personal Variables, whose start
fails at its Startup Deadline, naming the outdated Talgent Computer, until it upgrades. Raising
`COMPUTER_MINIMUM_VERSION` to this release refuses every new run on such a machine at Start Work, with
or without Personal Variables. A rollback drops the columns as the script's header describes; the
table and the Secret may stay. A machine downgraded to an earlier Talgent Computer ignores that a
reserved Harness process was created with Personal Variables and would start it without them, so stop
the Works starting on it first.

The Agent context's public API rules move from the HTTPRoute `web-api` into a new HTTPRoute
`agent-api`, since one route holds at most 16 rules: a deployment that applies objects one by one
applies `web-api`, `agent-api` and the SecurityPolicy `web-auth` together.

## The release that gives an Agent its Workspace Instructions

Apply
[`20261126-workspace-instructions.sql`](https://github.com/talgent-work/workbench/blob/v0.4.24/deploy/middleware/migrations/20261126-workspace-instructions.sql)
to the database named by `AGENT_MYSQL_DATABASE`, then deploy `controlplane` of this release;
an earlier `controlplane` keeps running against the new column. An Agent's owners now write its
Workspace Instructions, from Profile for a person's Work Agent, and every start of its Works writes
them into the Harness's instructions file at the Session Workspace root. A Work's selected
repositories are opened as the Harness's working directories, so each repository's own
instructions, Skills, agents and commands load from the first Turn. A rollback drops the column as
the script's header describes; Works already started keep the file their last start wrote.

## The release that lets a Share Link follow its file by identity

Stop `controlplane`, apply
[`20261125-share-link-file-id.sql`](https://github.com/talgent-work/workbench/blob/v0.4.24/deploy/middleware/migrations/20261125-share-link-file-id.sql)
to the database named by `WORKBENCH_MYSQL_DATABASE`, then deploy `controlplane` of this release.
The script replaces `storage_share_link.target_name` with `file_id` and revokes every active
Share Link: a stored link names no file identity, so share those files again. A Share Link now
reaches its file by a File ID kept with the file as the extended attribute
`user.talgent.file_id`: it follows renames and replacements, and a link to a deleted file answers
`404 not_found`, never reaching a later file of the same name. A rollback restores the column as
the script's header describes; revoked links stay revoked.

## The release that takes the Cloud's Capacity from its quota

ResourceQuota `agent-executions` in the sandbox namespace is now the Cloud's Capacity: controlplane
reads it at every Cloud admission, so a change applies from the next start, and a quota lowered
below what running Works hold seats nothing new until enough of them end. `computer.cloud.capacity`
is gone; a configuration that still sets it is ignored, so change the quota instead
([configuration](configuration.md#computer)). A rollback to the previous release takes
`computer.cloud.capacity` again.

## The release that streams only live frames and keeps one reader's trouble its own

Deploy `dispatcher`, `controlplane` and `streamgateway` of this release together: a Work's live
frames move to the NATS subjects `work.<id>.message`, `.state`, `.access` and `.diagnostic`, so
until all three run this release, readers miss live updates. `WatchStream` no longer replays
stored history; a product that reads it takes history from `ListMessagesBySession` and merges the
two by message ID ([contracts](https://github.com/talgent-work/contracts) v0.10.0). The
`streamgateway` serves at most `live.*` streams ([configuration](configuration.md#streamgateway))
and reports `streamgateway.live.frames.dropped` to the collector named by
`OTEL_EXPORTER_OTLP_ENDPOINT`. A rollback deploys the three services of the previous release
together.

## The release that keeps entries sharing one sign-in signed in when they refresh at once

Before deploying, apply
[`20261125-login-session-refresh-replay.sql`](https://github.com/talgent-work/workbench/blob/v0.4.24/deploy/middleware/migrations/20261125-login-session-refresh-replay.sql)
to the database named by `ACCOUNT_MYSQL_DATABASE`: it adds `login_session.replay_digest`,
`replay_secret` and `replay_ends_at`. Within `account.session-refresh-replay` (default `30s`), a
refresh secret Account just replaced gives back the same successor instead of revoking its Login
Session. Entries on sibling hosts that share the refresh cookie, and a browser whose refresh
response was lost, then stay signed in. A configuration that lists every `account` key needs
`session-refresh-replay` added ([configuration](configuration.md#account)). A rollback to the
previous release ignores the new columns.

## The release that tells Works of changes to their inputs and stops copying them onto Managed Computers

Before deploying, apply
[`20261120-work-inputs-directory.sql`](https://github.com/talgent-work/workbench/blob/v0.4.24/deploy/middleware/migrations/20261120-work-inputs-directory.sql)
to the database named by `AGENT_MYSQL_DATABASE`: it adds `agent_session.inputs_directory` with its
index and fills it for every Work not Closed. Agent then finds the Works a file change concerns
by it, and each such Work without a File Home receives a notice naming the changed file, the
operation and the time.

The platform no longer copies a Managed Work's inputs onto its machine: a start or Resume sends
the machine no inputs, and the Work's Agent downloads the inputs it needs. Remove
`agent-computer.content-address` and `agent-recovery.inputs-refresh-interval` from your
configuration, as the controlplane no longer reads them. Once every controlplane of this release
runs, apply
[`20261120-drop-input-copies.sql`](https://github.com/talgent-work/workbench/blob/v0.4.24/deploy/middleware/migrations/20261120-drop-input-copies.sql)
to the same database: it drops `inputs_due`, `inputs_directory` with its index,
`inputs_synced_at`, `inputs_sync_failures` and `inputs_sync_abandoned` from `agent_execution`. A
rollback to the previous release needs those columns back first.

Talgent Computer of this release no longer accepts input copies. Its first start removes the copies
an earlier release downloaded into each Work's `inputs/`, and leaves every other file there. A machine
still on an earlier release keeps running its Works, but their `inputs/` keeps its last copies,
read-only and no longer updated, until the machine upgrades.

## The release that lets owners add and publish their own Connectors

Before deploying, apply
[`20261120-owner-connectors.sql`](https://github.com/talgent-work/workbench/blob/v0.4.24/deploy/middleware/migrations/20261120-owner-connectors.sql)
to the database named by `WORKBENCH_MYSQL_DATABASE`: it gives each Connector an owner, a name unique
per owner, an icon and a publication time, and turns existing Platform Connectors Published. The
release changes the Connector contracts in step: every Connector request and Work Connector choice
names a Connector by its identity, so deploy every Workbench service and web app of the release
together. A platform operator withdraws a published Connector through the private
`marketplace.private.v1.ConnectorOperationService`
with the `connections.credential-token` bearer ([configuration](configuration.md#marketplace)).

## The release that serves Provider Connectors on Managed Computers

Nothing is required. A Work on a Managed Computer now keeps its remote Provider Connectors whose
Provider declares `target-credentials-expire: true`, reached through Talgent Computer's local proxy
([Computer protocol](computer-protocol.md#a-works-credentials-and-the-local-proxy)). A machine
still running an earlier Talgent Computer leaves those Connectors unavailable without blocking the
Work until it upgrades to this release's Target Version; raise `COMPUTER_MINIMUM_VERSION` to it
to refuse runs on such machines instead.

## The release that lets Cloud Works reach declared enterprise networks

Nothing is required: without `ENTERPRISE_NETWORKS` sandboxes reach no private network, as
before. To let Cloud Works reach internal services, declare `ENTERPRISE_NETWORKS` and the cluster's own
ranges, `CLUSTER_NETWORKS`, in the environment, then deploy ([Enterprise networks](self-hosting.md#enterprise-networks)). The base now renders the
NetworkPolicy `sandbox-enterprise-networks` in `talgent-sandbox`, empty unless networks are
declared.

## The release that makes Providers deployment declarations

Every Provider owners authorize is now declared in configuration with the targets its credentials
reach ([configuration](configuration.md#marketplace)); the old keys are not read. Before
deploying:

1. Apply
   [`20261119-provider-target-credentials.sql`](https://github.com/talgent-work/workbench/blob/v0.4.24/deploy/middleware/migrations/20261119-provider-target-credentials.sql)
   to the database named by `WORKBENCH_MYSQL_DATABASE`: it widens
   `scm_provider_authorization.provider`, adds `target_credentials_json`, and adds
   `credentials_expire_at`, which the renewal sweep now selects by.
2. Create the Secret `provider-credentials` with `PROVIDER_CREDENTIAL_CIPHER_KEY` set to the
   value of `github-scm`'s `GITHUB_SCM_TOKEN_CIPHER_KEY`, which then leaves `github-scm`.
   Existing authorizations stay readable only under the same key.
3. Move a profile's configuration:

   | Old key | New key |
   |---|---|
   | `marketplace.provider-connectors[]` entry `name: x` | `marketplace.connectors.x`, without `name` and `authentication` |
   | `marketplace.connections.github.enabled` | `marketplace.providers.github.enabled` |
   | `marketplace.connections.github.oauth-client-id`, `oauth-client-secret` | `marketplace.providers.github.client-id`, `client-secret` |
   | `marketplace.connections.github.token-cipher-key` | `marketplace.connections.credential-cipher-key` |
   | the `github` Provider's fixed targets `github-api`, `github-remote-mcp` | `marketplace.providers.github.targets`, declared by the base |

   A Connector authenticated by a Provider names a target that Provider declares, and a remote
   one lies within that target's hosts.

A Work's Credential Proxy now binds each Provider credential to its target's declared hosts,
paths and methods. The base declares GitHub's targets as they were bound before: `github-api` on
every path and method of `api.github.com`, and `github-remote-mcp` on `/mcp` and `/mcp/` of
`api.githubcopilot.com` with `GET`, `POST` and `DELETE`. A profile that redeclares them keeps
those `paths` and `methods`. A deployment whose GitHub App is on a GitHub Enterprise Server
declares `github`'s targets on that server's hosts: the controlplane refuses to start while they
name GitHub.com's.

## The release that upgrades OpenSandbox to 1.2.1

`apply-opensandbox.sh` upgrades the OpenSandbox Controller, Server, CRDs, execd and egress to
1.2.1. A deployment that sets `TALGENT_EXECD_IMAGE` points it at a 1.2.1 execd image or unsets it
to take the pinned one. Sandboxes keep the execd they started with until their Work starts again.

## The release that fixes a Work's Work Caller, Work Key and File Home

A Work now fixes three facts at creation in place of its Project and Work Subject: its Work
Caller (in whose name it runs), its Work Key and its File Home. Existing Works, Agent Accounts and
measurements are not converted. Before deploying, in this order:

1. Bring each MySQL database to the schema in `deploy/middleware/init/`: `agent_work` and
   `agent_account` replace their Project and Work Subject columns with `work_caller_*`,
   `work_key_*` and `file_home_*`. Recreate those tables; their rows are not migrated. Then
   apply
   [`20261113-work-caller-locators.sql`](https://github.com/talgent-work/workbench/blob/v0.4.24/deploy/middleware/migrations/20261113-work-caller-locators.sql)
   to the database named by `AGENT_MYSQL_DATABASE`: it renames the Locator conditions each
   AgentDefinition's Work Layout stores, `subject` to `file_home` and `project` to
   `work_caller`, without which no Work starts.
2. Drop `talgent_trace.trace_work_measurements`; the ClickHouse schema step refuses to apply
   while the table still has `project_id`, then creates it afresh with `work_caller` and
   `work_key` in place of the Project and Application columns.
3. Move a profile's `agent-built-in-plugins.project` list to
   `agent-built-in-plugins.work-caller-kinds.<kind>`, under the Work Caller kind whose Works load
   it, such as `project`. A Work loads the Built-in Plugins of its Work Caller's kind only.
4. Replace `trace-access.project-access-address` with
   `trace-access.work-caller-access-addresses.<kind>`, one address per Work Caller kind an
   extension defines ([configuration](configuration.md#trace)).
5. Deploy the entry together with the services: an agent token's `work_caller`, `work_key` and
   `file_home` claims become `x-talgent-work-caller`, `x-talgent-work-key` and
   `x-talgent-file-home`, and an agent request without a Work Caller is refused. Running Works
   get new tokens when they start again.

Contracts v0.7.0 carries the three facts. A web app built on `@talgent/workbench-ui` names an
Extension Work by its Work Caller: `useWorkTrace`, `WorkUsageReader` and the `trace` reading take
`workCaller` (`{ kind, id }`, left out for a Standalone Work) where they took `projectId`.

## The release that removes the v1 PersonalWorkService

Nothing to do beyond deploying it and re-applying the `web-api` HTTPRoute and the `web-auth`
SecurityPolicy, which no longer route `/api/agent.public.v1.PersonalWorkService`. A client still
on that service moves to `agent.public.v2.WorkService` (contracts v0.6.0) before upgrading; a web
app moves to `@talgent/workbench-ui` 0.4.0 or later.

## The release that lets Applications run Works

Before deploying, in this order:

1. Confirm the public catalog lists the `talgent` release that declares the Startup Agent
   `work-executor` (renamed from `personal-work-executor`).
2. Bring each MySQL database to the schema in `deploy/middleware/init/`: this release adds the
   Application tables, `agent_work_label` and owner columns, and renames installation and
   authorization owners to `owner_id`. The deploy creates missing tables; existing tables need
   the new columns before controlplane starts.
3. Run `scripts/deploy/bootstrap-kafka.sh`: it creates `account.integration.v1.ApplicationRemovedV1`.
4. Deploy with the ClickHouse schema step (leave `TALGENT_SKIP_CLICKHOUSE_MIGRATION` unset): it
   adds `trace_work_measurements.application_id`.
5. Deploy the entry together with the services: it forwards an agent token's `application_id`
   claim as `x-talgent-application-id`.

What changes:

- **Applications.** A third-party program registers as an Application, exchanges its client
  credentials at `POST /auth/token` for a short-lived token, starts Standalone Works with
  `agent.public.v2.WorkService` and drives them with `agent.public.v1.AgentWorkService`. It
  reaches only its own Works, files, Share Links and usage; its Works run under one Agent named
  after it, only on a Cloud. Its owner manages it in the web app (Applications in the account
  menu): credentials, the Agent's name, icon, Soul and Work defaults, Plugins, Connectors,
  Provider Authorizations, its Works read-only, usage, and removal. A removed Application's
  secrets stop at once and Agent closes its open Works; its owner still reads them.
- **Work Labels.** `StartWorkRequest.labels` attaches `key=value` pairs a Work keeps for its
  life; `ListWorks` narrows by them and by Work State, usage breaks down by one label key, and
  Observability resolves labels to Works through Agent rather than storing them.
- **Application MCP endpoints.** `StartWorkRequest.application_mcp_endpoints` gives one Work the
  Application's own MCP servers; the Work sends each endpoint's headers unchanged for its life,
  no read returns them, and a value containing `${` is refused.
- **Neutral Work API.** `agent.public.v2.WorkService` (`StartWork`, `ListWorks`, ...) replaces
  `agent.public.v1.PersonalWorkService`.
- **Configuration.** controlplane reads `marketplace.account.address` and
  `trace-access.account-address` (both default to its own listener) and
  `account.application-token-lifetime` and `account.application-secret-overlap`
  ([configuration](configuration.md)).

## The release that names the Work API neutrally

Nothing to do beyond deploying it; the entry routes `/api/agent.public.v2.WorkService`. A
client of `agent.public.v1.PersonalWorkService` moves to `agent.public.v2.WorkService`, which
serves the same operations as `StartWork`, `ListWorks`, `ChangeWorkTitle`,
`GetWorkStartOptions`, `ListWorkStartRepositories` and `GrantWorkShare`; a Library Work reports
`standalone` where it reported `personal`. PersonalWorkService is deprecated and is removed in a
later release.

A web app built on `@talgent/workbench-ui` imports the renamed pages and hooks:
`pages/workbench/standalone-works-page` (`StandaloneWorksPage`),
`pages/workbench/standalone-work-page` (`StandaloneWorkPage`) and `lib/standalone-work-service`
(`useStandaloneWorks`, `useStartWork`, `useChangeWorkTitle`, `useGrantWorkShare`).

## The release that installs each Plugin release once per Harness state

Before deploying it, run [`20261112-plugin-catalog.sql`](https://github.com/talgent-work/workbench/blob/v0.3.13/deploy/middleware/migrations/20261112-plugin-catalog.sql) against the
database named by `AGENT_MYSQL_DATABASE`, with no Work starting. When the Marketplace catalog's
configured name (`marketplace.name`) is not `talgent`, set it first in the same session:
`SET @catalog_name = '<name>';`. The script names each Work's retained releases after that
catalog and adds `execution_plugin_result.loaded_version`; this release cannot read a Work whose
releases name no catalog.

Every Work now installs its Plugins from a marketplace named after the catalog, so a release is
installed once per Harness state and later Works load it without installing. Each Work loads
the latest installed release and reports the version it loaded; `version_mismatch` is gone, and
the script turns past outcomes recorded with it into loaded ones. A start whose startup Agent the
latest release dropped runs without one and logs the warning `work starts without its startup
Agent`. The first preparation in each Harness state removes the packages, registrations and
install records of the per-Work `talgent-work-*` marketplaces, and every preparation removes
cached releases no install record references.

## The release that stops waiting for Claude Code's title

Nothing to do beyond deploying it. Claude Code never titles a conversation that runs a
SessionStart hook, as every Work does through its built-in Plugin, so the previous release's
title reporting is removed; a Personal Work keeps its first input's first line, cut to 80
characters, until its owner renames it. The column `agent_session.display_title_chosen` the
previous release added is no longer read; drop it once this release runs:
`ALTER TABLE agent_session DROP COLUMN display_title_chosen`.

## The release that titles Personal Works by their conversation

Before deploying it, run
[`20261112-display-title-chosen.sql`](https://github.com/talgent-work/workbench/blob/v0.3.7/deploy/middleware/migrations/20261112-display-title-chosen.sql)
against the Workbench's MySQL database; it adds `agent_session.display_title_chosen` and can run
while the previous release serves.

A Personal Work now takes the title Claude Code gives its conversation, usually within its first
Turn, until its owner renames it; until then it shows its first input's first line, cut to 80
characters. Every existing Work counts as not renamed, so one its owner renamed takes Claude
Code's title at its next Turn. A Work whose model provider cannot serve Claude Code's title
request keeps the first line.

## The release that installs each Plugin once

Nothing to do beyond deploying it. Preparation ran `claude plugin update` after every Plugin
install, though only a Plugin a reused workspace recorded at another release needs it; each
update re-checks the package's source and took about 18 seconds even when it changed nothing.
A Plugin the workspace had not installed, or had at the pinned release, is no longer updated;
install records that cannot be read keep the update.

## The release that loads Plugins versioned by their pin

Nothing to do beyond deploying it. A Plugin versioned by its pin, because its `plugin.json`
names no version, is reported by Claude Code without a version; its loading was recorded as
`version_mismatch` although it was loaded. A Plugin reported without a version now counts as
loaded; a different reported version is still a mismatch.

## The release that versions unversioned catalog Plugins

Nothing to do beyond deploying it. Synchronizing `claude-plugins-official` no longer ends
`partial_failure`:

- A Plugin whose `plugin.json` and catalog entry name no version is now published, versioned by
  what its entry is pinned to: the first 12 hex characters of its commit, of the catalog's commit
  for a package inside the catalog repository, or of its archive's SHA-256. Each new commit is a
  new release; an unchanged pin keeps its release without being fetched again.
- An entry whose source runs a command on the installing machine, such as `xcode`, is skipped
  and logged as the warning `catalog skipped a plugin the platform cannot acquire`; the run
  still succeeds.

Until this release runs, a synchronization still ends `partial_failure` on those entries, so
`scripts/deploy/request-catalog-sync.sh` exits 1 while the previous release serves. When every
failure it prints is `claude-plugins-official` with `explicit plugin version is required` or
`unsupported plugin source`, the catalog was otherwise published: check the Plugin you need is
listed and go on.

## The release that renames the core plugin to `talgent`

### Upgrade in this order

This release changes stored data and every service image, so upgrade in this order:

1. **Synchronize the catalog.** Run `scripts/deploy/request-catalog-sync.sh` while the previous
   release still serves, and confirm the catalog lists `talgent`: the script exits 0 only when the
   synchronization succeeded, and prints each source or Plugin that failed otherwise. Run it with
   the new release's checkout; it needs `kubectl` access to the namespace, `curl` and `jq`.
   It reads the agent control token, `AGENT_CONTROL_TOKEN` in Secret
   `native-execution-control`, port-forwards to `controlplane:8080`, and calls the private RPC
   `marketplace.private.v1.SynchronizationService/RequestSynchronization` as a `POST` with
   `Content-Type: application/json` and `Authorization: Bearer <token>`. It then waits, at most
   `CATALOG_SYNC_TIMEOUT_SECONDS` (default 600), for the run to finish. The same call by hand:

   ```bash
   kubectl -n talgent port-forward svc/controlplane 18081:8080 &
   TOKEN=$(kubectl -n talgent get secret native-execution-control -o jsonpath='{.data.AGENT_CONTROL_TOKEN}' | base64 -d)
   curl -fsS -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{}' \
     http://127.0.0.1:18081/marketplace.private.v1.SynchronizationService/RequestSynchronization
   # Poll until run.status is succeeded
   curl -fsS -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{}' \
     http://127.0.0.1:18081/marketplace.private.v1.SynchronizationService/GetSynchronization
   ```

   Do not go on until the catalog lists `talgent`: the rename migration points stored
   references at it. Until [the release that versions unversioned catalog
   Plugins](#the-release-that-versions-unversioned-catalog-plugins), a synchronization ends
   `partial_failure` on the `claude-plugins-official` entries that name no version or run a local command, so the script
   exits 1 even when `talgent` was published; when those are the only failures it prints, check
   the catalog lists `talgent` and go on.
2. **Apply the migrations, with no Work starting.** Apply
   [`20261111-core-plugin-rename.sql`](https://github.com/talgent-work/workbench/blob/v0.3.13/deploy/middleware/migrations/20261111-core-plugin-rename.sql),
   [`20261111-execution-start-causes.sql`](https://github.com/talgent-work/workbench/blob/v0.3.13/deploy/middleware/migrations/20261111-execution-start-causes.sql) and [`20261111-retry-ceilings.sql`](https://github.com/talgent-work/workbench/blob/v0.3.13/deploy/middleware/migrations/20261111-retry-ceilings.sql) as described below.
   Apply them when no one is starting a Work: a start in flight across the migration may be rejected,
   and its Work then needs a Restart.
3. **Upgrade every service image together.** Deploy the release's images of `controlplane`,
   `dispatcher`, `streamgateway`, `computer-gateway` and `workbench-web` at once, as in
   [section 7](self-hosting.md#6-deploy), not one service at a time. Extensions check each
   service's contracts version when they start, so a service left on the previous image keeps
   them from starting.

### Breaking: the core plugin is renamed `talgent`

The core plugin every Work loads, `talgent-runtime`, is now `talgent`, with no alias. Its Skill
for the core's public API moved to a plugin of its own, `talgent-api`, as the Skills
`publishing-artifacts` and `reading-personal-library`. Both plugins are published under
Apache-2.0 to the public marketplace, `talgent-work/marketplace`, which no longer lists
`talgent-runtime`.

Every Work loads both by default: `agent-built-in-plugins.platform` is `[talgent,
"${AGENT_API_PLUGIN:talgent-api}"]`. With `AGENT_CORE_API_ACCESS=disabled` the base empties
`AGENT_API_PLUGIN`, and Works load `talgent` alone. A profile that sets
`agent-built-in-plugins.platform` names `talgent` in place of `talgent-runtime`.

Stored uses of the old slug are rewritten by
[`20261111-core-plugin-rename.sql`](https://github.com/talgent-work/workbench/blob/v0.3.13/deploy/middleware/migrations/20261111-core-plugin-rename.sql): AgentDefinitions' required
Plugins and Startup Agents, Works' retained Plugins and Startup Agents, and personal
installations; a person who already installed `talgent` keeps that installation and loses the
`talgent-runtime` one. Existing Works do not gain `talgent-api`. Executions queued or starting
when the script runs still reference `talgent-runtime`, so upgrade while no Work is starting,
or Restart those Works afterwards. Following [the upgrade order](#upgrade-in-this-order):

1. Make sure the catalog lists `talgent`: controlplane synchronizes its sources every
   `marketplace.synchronization.interval-seconds`; `scripts/deploy/request-catalog-sync.sh`
   starts a synchronization at once and waits for it
   ([configuration reference](configuration.md#marketplace)).
2. Apply the script, as the database owner, to the database named by `AGENT_MYSQL_DATABASE` and
   to the one named by `WORKBENCH_MYSQL_DATABASE` (once, where they are the same). It is safe
   to apply again.
3. Deploy the release. A running Work takes up `talgent` at its next start, Resume or Restart.

Rolling back takes the reverse rewrite, `talgent` back to `talgent-runtime` in the same places,
with the previous images.

### Retries end, and a failed start names its cause

No background retry runs without end any more. Each one stops at a ceiling or a deadline, and
the attempt that exhausts it logs an error naming what failed and why:

- A recovery task (an execution's reconciliation or long step, a Work's recovery) retries at
  most 10 times per wake. The recovery sweep wakes the object again on its next interval.
- A Work Reclamation Request retries at most 25 times, then logs `work reclamation failed` with
  the Work. The removal of a reclaimed Directory's content retries at most 25 times within 6
  hours, then logs `reclaimed content removal failed`. Neither is retried afterwards, so treat
  either log as a reclamation left to an operator.
- Every task worker logs `task retries exhausted` for a task it gives up.
- Dispatcher gives up an exit fact Agent keeps failing to take after about five minutes, and
  the next connection delivers it again. It gives up an input flush after 30 failed buffer
  reads. The sandbox observer gives up a wake after 10 failed retries.
- Syncing a Managed Work's input copies stops after 30 failed attempts, about three sweep
  wakes, and logs `input copy sync abandoned` with the execution and its Work. The execution
  records the cause in `agent_execution.inputs_sync_abandoned`. Before, the sweep retried it
  every minute for as long as the run lasted. The copies are not synced or refreshed again
  until a file in the Work's inputs changes, which starts a new sync.
- A Resume a Managed Work is owed on its Computer's reconnection stops after 30 retries that
  fail without an answer, and logs `owed resume abandoned` with the Work and its Computer. The
  input stays buffered, and the Work's next Resume reads it.

A start whose own request can never succeed now fails on its first attempt, naming the cause.
An example is a retained Plugin release whose native entry names another plugin. Before, such
a start retried until its Startup Deadline. A start that misses its Startup Deadline now names
the step that failed last as well, such as `Last error: creating the execution environment
failed.`

A start into a fresh sandbox no longer spends a retry on execd starting late: before its first
command it waits up to a minute for execd to answer. An execd that does not answer by then fails
the attempt as `execd: not ready`.

To upgrade, apply [`20261111-execution-start-causes.sql`](https://github.com/talgent-work/workbench/blob/v0.3.13/deploy/middleware/migrations/20261111-execution-start-causes.sql) and
[`20261111-retry-ceilings.sql`](https://github.com/talgent-work/workbench/blob/v0.3.13/deploy/middleware/migrations/20261111-retry-ceilings.sql) to the database named by
`AGENT_MYSQL_DATABASE` before you deploy, beside the rename script
([upgrade order](#upgrade-in-this-order)). They add `agent_execution.rejection_reason`,
`startup_setback`, `inputs_sync_failures` and `inputs_sync_abandoned`, and
`agent_session.reach_resume_failures`, and you can apply them again safely. The previous release ignores these columns, so a rollback needs only the previous
images.

### A removed catalog source is retired

Removing a source from `marketplace.synchronization.acquisition.sources` now withdraws it at
the next synchronization. Its releases and catalog entries are soft-deleted, and each archive
of it that no configured source's release shares is deleted from the marketplace directory, so
`/marketplace/archives/<sha256>.zip` stops serving it. Before, they stayed, and the archives of
a removed private source stayed downloadable without sign-in. controlplane logs
`catalog retired a release of a removed source` and
`catalog removed an archive only a removed source referenced` for each.

A Work that started with a Plugin of a removed source takes up the current release by slug at
its next start, Resume or Restart. Where no configured source lists that Plugin, its
installation fails and the rest of the start proceeds. Nothing to do when upgrading: the first
synchronization of this release retires the sources removed before it, and adding a source back
publishes it again.

### First-party plugins are published from their own version

`scripts/marketplace/publish.sh` publishes a plugin's first release at the version its
`plugin.json` names, and never below it. It published `talgent` and `talgent-api` at `0.0.1`
although they name `0.1.0`; their next publication is `0.1.0`.

### Breaking: Marketplace Sources take no credentials

Every catalog source is public: an HTTPS address with no credentials or query, a GitHub
`owner/repo`, or a catalog on disk. A source's `credentials` setting is no longer read, and a
source with an SSH address, as every credentialed source had, stops controlplane at startup
naming it. Move such a source to a public HTTPS address and drop its `credentials`.

`CONTROLPLANE_PROFILE` no longer mounts Secret `controlplane-profile-secrets` at
`/etc/talgent/profile`; a profile that names files there must stop doing so, and the Secret can
be deleted.
