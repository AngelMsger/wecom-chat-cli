# Changelog

## Unreleased

## [0.6.2] - 2026-12-21

- Upgrade `agent-cli-kit` to `v0.10.1`. A headless session sharing a config
  directory now reports incomplete replacement or logout for credentials
  recorded in an unavailable keychain. Fresh headless accounts still use
  the file fallback without launching D-Bus. Unix file replacement restores
  mode `0600`. Secret Service providers can expose `login` without `ReadAlias`,
  and malformed collection lists cause a storage error.

## [0.6.1] - 2026-12-20

- Upgrade `agent-cli-kit` to `v0.10.0` so Linux and Unix environments without a
  Freedesktop Secret Service daemon or collection automatically fall back to the
  `0600` credentials file instead of failing `connect` credential storage with
  `CREDENTIAL_SAVE_FAILED` (without spawning `dbus-launch`).
- Bump the pinned Go toolchain in `go.mod` to `go1.27.5` and refresh
  `golang.org/x/net` to `v0.64.0` so `make vuln` reports zero vulnerabilities.

## [0.6.0] - 2026-11-30

- Add offline `skill install` to native and npm installations. Detect agent hosts, select project or explicit destinations, and refresh the managed guide without an overwrite flag.
- Add `skill path`, `skill show` and `skill status`, with a versioned loaded-context handshake. Ship companion Skill 0.6.0.

## [0.5.1] - 2026-11-29

- Pin agent-cli-kit v0.9.1. A standalone checkout can locate the shared CLI contract in the pinned module and the workspace rules in a sibling hub.

## [0.5.0] - 2026-11-29

- Serialize concurrent connection and relay diagnostics. Validate saved profile and context conflicts before updating setup files.
- Require explicit write intent to persist listener transitions and drain notifications. Preview these operations with `--dry-run`.
- Update the companion Skill to 0.5.0.

- Safely remove confirmed dead stale Unix sockets (`ECONNREFUSED` plus inode
  re-verification) on broker startup while rejecting live sockets and non-socket
  files; preserve broker error `details`, `retryable` and `http_status` in
  `broker.Call`; classify read-op timeouts as retryable `SCAN_TIMEOUT`.
- Report the exact failing path and curated reason in `UNSAFE_PATH` without
  weakening ancestor checks or exposing file contents; keep single-hard-link
  enforcement on private lock files.
- Separate `scan_retry_limit` (including `-1` for unlimited steady-state
  exponential backoff) and `delivery_retry_limit` with `retry_limit` fallback;
  retry transient local `BUSY`/`SCAN_TIMEOUT`/`BROKER_UNAVAILABLE` scans without
  relaxing delivery retries; add `--retry-scan`, continuous `--duration 0` /
  `--max-batches 0`, persisted sanitized failure diagnostics and queue age.
- Decouple relay operational tuning (`timeout_seconds` up to 120s, retry limits,
  batching, pacing and explicit `proxy_url`) from `ConsumerDigest` with in-place
  v0.4.0 migration preserving `legacy_consumer`, historical batch IDs, receipts,
  and never-attempted expiry semantics.
- Distinguish pre-connect DNS/dial/proxy/TLS failures (`RELAY_UNREACHABLE`,
  retryable within `delivery_retry_limit`) from post-send uncertainty
  (`RELAY_OUTCOME_UNKNOWN`, halting until `relay resolve`) in `http_accepted`
  webhook mode, without inheriting ambient HTTP proxy variables.
- Persist sanitized `reply_failure` diagnostics (`phase`, `code`, numeric
  `upstream_errcode`) on failed and uncertain WebSocket replies and expose them
  in `event get` and `reply get` without weakening at-most-once send enforcement.
- Update `github.com/gorilla/websocket` to `v1.5.4-0.20240701034025-d67f41855da4`
  (fixing `GO-2026-6278`) and refresh `golang.org/x/{net,sys,term}` (`go 1.26.0`,
  pinned `toolchain go1.27.4`) so `make vuln` reports zero vulnerabilities.
- Add Go-native `relay check` and `relay notify` listener health checks and
  edge-triggered FIFO notification delivery (`internal/monitor`), probing real
  broker connectivity via existing operator `status.connected` without altering
  `WatchMetadata`, alerting dynamically against earliest `reply_expires_at`
  (handling short TTL policies down to 10s), and stripping `WECOM_CHAT_*` from
  alert handler environments.
- Harden systemd recovery in `deploy/wecom-chat.service` (`Restart=always` with
  `RestartPreventExitStatus=3 4 5 6 10 11` and `OnFailure=wecom-chat-alert@%n.service`)
  so `CONNECTION_DISPLACED` (exit 11) stays stopped while unexpected crashes get
  bounded recovery, alongside reference health/notify timer and path units.
- Add named client contexts (`config path|get-contexts|set-context|use-context|delete-context`,
  preserving legacy `config example` and `config validate`), offline-by-default
  `connect` (writing `profile.yaml`, strict `broker.json`, optional `relay.json`,
  named context and optional OS keyring secret without dialing WeCom), unified
  `serve` (orchestrating broker and optional relay over the same `broker.lock`,
  `0700`/`0750` directories and dual sockets while top-level `status` continues
  to query the broker), and `auth logout`.

## [0.4.0] - 2026-11-12

- Add trusted-service `relay run/status/resolve` with a durable metadata outbox,
  quiet baseline or explicit replay, bounded session/epoch batching, deadline
  filtering, persisted pacing/retries and terminal delivery errors. Use the
  Channel explicit-ACK contract or opt-in Grok HTTP-200 acceptance; ambiguous
  requests stop until evidence-based reconciliation, never automatic replay.
- Preserve attempted batch identity across retry-budget resets and deadlines;
  resume verified HTTP rejection with its remaining retry budget.
- Add supervisor-owned `relay claim/consume`: atomic batch/event deduplication,
  retained work for recovery and separate processed/failed status. Claims do not
  issue task grants, approve replies or give a model operator access. Update
  the companion Skill to 0.4.0 and document the remaining trusted host adapter.
- Add explicit scope/progress metadata to operator watch pages without changing
  existing event-reference or opaque-cursor formats.
- Pin Go 1.27.4, including the net/http fix for GO-2026-6859, as HTTP webhook
  delivery now uses the family transport.

## [0.3.0] - 2026-11-10

- Index the latest assignment per session/epoch once per watch snapshot, retaining
  supersession by revoked/closed tasks without repeated suffix scans or session
  hashes. Bound watch long polls by the remaining invocation time, preserving
  filtered progress before the CLI deadline instead of rescanning it next run.

- Make `event watch` quiet by default, with explicit `--replay` and a separate
  policy/ledger-bound pending feed. Emit metadata references for live unassigned
  messages, retaining full content in scoped task and operator audit reads.
  Exclude closed, assigned, expired and stale work before host scheduling; preserve
  later messages in busy sessions for ordinary host queuing.
- Keep filtered long-poll wakeups silent and return resumable idle checkpoints.
  Rename the misleading watch `delivered` count to `emitted`, explicitly marking
  the checkpoint stage. Legacy watch/list cursors require deliberate migration.
- Document the actual pull-based supervisor sequence, zero-idle-inference target,
  transactional host enqueue/dedupe and ambiguous-job recovery. No Grokbot SDK,
  webhook trigger or end-to-end exactly-once guarantee is implied.

## [0.2.0] - 2026-11-10

- Adopt agent-cli-kit v0.9.0 after reviewing Dependabot PR #1 and validating the
  pinned dependency. Its changed HTTP redirect/doctor path is not used by Chat's
  dedicated WebSocket and Unix-socket transports.
- Align the public README with the CLI family: product poster, badges, features,
  official-CLI positioning, installation, quick start, commands, output/error
  contracts, Skill, development, documentation, related tools and license.
- Publish the GitHub Pages documentation site and add the product poster to the
  generated operator guide and site share metadata. No binary/npm release is implied.

- Pin the family Go 1.27.3 toolchain and update x/sys to v0.44.0, removing a
  Windows-only module advisory even though Windows is not a supported target.
- Add public-repository bootstrap, Linux/macOS CI, isolated Linux checks, Pages,
  issue/PR templates, private security reporting and kit dependency updates.
- Generate a searchable static documentation site while preserving existing
  per-command Markdown URLs; add host/task explorer and family navigation.
- Prepare tag-driven native releases, SHA-256 assets and the npm OIDC installer;
  inject version/commit/build time through the family build pipeline. No release
  or registry publication is performed by repository bootstrap.

- Require capability-authenticated, single-event worker operations. Full inbox,
  grant issuance/revocation and session reset now require the operator socket.
- Bind grants to event, policy, session epoch, broker/connection generation and
  expiry; serialize same-session work and fence stale results after reset.
- Replace direct sends with immutable drafts and exact-digest independent review.
  Default policy is review; optional automatic replies use reviewed literals only.
- Replace model-controlled quarantine with immutable risk reports that cannot
  change user permissions. Operator quarantine/block/watch/clear remains available.
- Introduce strict version 2 policy and migrate version 1 ledgers while preserving
  replay history, memory and send outcomes. Legacy events cannot acquire grants.
- Retain token hashes only; disclose a grant once to the operator and read worker
  credentials from the dedicated environment, never argv or JSON bodies.
- Extend adversarial authorization, send-outcome, migration, CLI/socket and distinct
  OS-identity tests. Update host integration, security guidance and command reference.

## Initial local prototype

Added WebSocket intake, provenance, bounded watches, protected durable state,
reply deduplication, heuristics and OS-separated sockets. The prototype's direct
send and model quarantine commands are superseded by the version 2 contract.
