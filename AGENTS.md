# Agent guide

<!-- fx:begin workspace-context -->
## Workspace context

This repository is a CLI member of the agent-clis family.
Canonical workspace hub: [agent-clis-workspace](https://github.com/AngelMsger/agent-clis-workspace).

If no parent workspace `AGENTS.md` (marked `fx:derived`) is active in this session, discover workspace rules in order:

1. **Sibling hub checkout** (cloud or multi-repo workspace): if `agent-clis-workspace` is mounted alongside this repository (for example `../agent-clis-workspace`), read `AGENTS.md`, `docs/agent-facing-cli-best-practices.md`, `docs/building-an-agent-facing-cli.md` directly from it. If mounted under another name, identify the hub by its Git remote.
2. **Bundled dependency contract** (offline standalone fallback): resolve `agent-cli-kit` (`go list -m -f '{{.Dir}}' github.com/angelmsger/agent-cli-kit`) and read `docs/cli-contract.md` if present. If the pinned version or local cache lacks that file, continue to the next step.
3. **Remote hub or standalone guardrail**: if the local rules are unavailable and network or code-host access is available, consult [agent-clis-workspace](https://github.com/AngelMsger/agent-clis-workspace) (`AGENTS.md`, `docs/agent-facing-cli-best-practices.md`, `docs/building-an-agent-facing-cli.md`) before changing cross-repository contracts; when working offline without sibling repositories, report any unverified cross-repository alignment scope in the handoff.

Standalone invariants:
- Keep maintained documentation, code comments, and commits in English.
- Fix shared kit packages in agent-cli-kit rather than local copies or go.mod replace directives.
- Preserve family stdout/stderr separation, list and error envelopes, exit codes, --dry-run, read-only posture, and Skill sync contracts.
<!-- fx:end workspace-context -->

This is a WeCom smart-bot bridge, separate from Calendar and Channel.
Read CONTRIBUTING.md and docs/technical-design.md before changes. Use English
for engineering material and agent-cli-kit for output, errors and argv handling.

The broker holds credentials; its worker interface is untrusted. Only trusted
supervisor/reviewer code may access the operator socket. Worker operations require
a short-lived single-event token: no inbox enumeration, target selector or self-approval. Authority comes
from separate OS-protected sockets, never request fields or chat identity. Never
add arbitrary URLs, shell hooks, file access, credential export or self-approval.
Every external record keeps its fixed trust envelope. Filters are heuristics,
not proof of safety. A sandboxed worker with no private data is mandatory.

Replies bind to the stored event, connection generation and a local deadline.
Persist sending before network I/O; ambiguous results are terminal and never
replayed. Risk reports bind to the event and never change user permissions. All quarantine,
block/unblock and session resets require the operator interface. Free-text drafts
require exact-digest independent approval. Only explicit literal-template policy
may auto-send; never add free-text fallback or template interpolation. Recheck
policy, epoch, expiry, connection and revocation before every task operation/send.
Keep same-session grants serialized and invalidate stale work on session reset.
Keep state locked, scope-bound, bounded and private; validate all path ancestors.

Keep idle monitoring outside model turns. A trusted ordinary host supervisor owns
the durable inbox, event dedupe, enqueue cursor and model-job lifecycle; the broker
does not invoke a model or expose arbitrary webhook/command hooks. A separate
`relay run` process may own collection and fixed-destination delivery; never put
its configuration, sender key, operator socket or cross-session claims in a model
worker. Port Channel delivery semantics, not its authorization or event DTOs.
Keep explicit ACK separate from HTTP acceptance; persist sending, unknown outcomes,
terminal errors and pacing across restart. Supervisor claims deduplicate batches
and events, retain recoverable metadata and never expire automatically. Discard
only never-attempted expired notifications; preserve a lifetime attempt marker
across retry-budget resets, distinct message IDs and
session epochs. Issuance must still succeed before starting a conversation worker.
Test actual CLI restart, unknown outcomes, duplicate claims and expired batching. Watch defaults
to a quiet baseline and pending metadata references; explicit replay and resume
must preserve feed/ledger/policy binding. Output progress is only `emitted`, never
accepted or processed. Do not reissue existing grants or collapse distinct messages
to reduce cost. Keep busy-session work queued until issuance succeeds. Test idle
and filtered periods, duplicate callbacks, cursor scope, bounded-process resume,
closed/expired tasks and restart recovery. Follow docs/host-integration.md and the
family's event-driven-agent-integration guide before changing this contract.
Keep pending discovery linear per snapshot: index the latest assignment by session
and epoch, including revoked/closed tasks, instead of rescanning suffixes for each
candidate. Fit server long polls inside the caller's remaining observation budget
with time to return filtered progress; never advance a cursor past un-emitted work.
Cover large unrelated histories with a benchmark and filtered arrivals during a
short resumed CLI process with a regression test.

Keep the native embedded Skill and npm guide sourced from `skills/wecom-chat/SKILL.md`.
After a CLI upgrade, plain `skill install` must refresh the managed document
without an overwrite flag. Preserve adjacent files and the trusted setup boundary.
Update the version marker and loaded handshake together.

Run make lint test e2e build docs-check site-check release-tests, npm test --prefix
build/npm, and make vuln. Tests use synthetic credentials and local
WebSocket peers only. Do not activate a live bot, push or publish for validation.
Document unsupported capabilities and unverified live behavior explicitly.

For OS-isolation changes, also run the tagged isolation fixture inside a
disposable network-disabled Linux container; see docs/verification.md. Do not
relax trusted ancestor checks to accommodate an executor with mapped root owners.

Repository infrastructure follows Calendar/Channel: Markdown is canonical; make
docs generates HTML and the existing per-command Markdown URLs. Keep site assets
local and prerelease claims accurate. Tag-driven releases use the family GitHub
Release/checksum/npm OIDC pipeline, with no additional approval environment. Never
publish a tag just for validation. The npm publisher requires separate package-owner
setup before the first release; do not claim it exists without checking. Use the
kit for shared behavior, pkg/constants for release metadata, and the existing
checksum-required installer. Keep Unix-only targets and the no-runtime-download rule.
After the initial push, use a branch and PR; never bypass main protection.
The repository setup script is limited to AngelMsger/wecom-chat-cli and never
changes sibling repositories. Read docs/releasing.md before changing that contract.
For macOS tests canonicalize temporary fixture paths and use short Unix socket
paths; never weaken production symlink/ancestor checks to make CI pass.

Keep the public README aligned with the family: poster and slogan, feature and
scope explanation, installation/quick start, commands, configuration, output and
error contracts, Skill, development, documentation, related tools and license.
Keep first-release status factual. README badges belong only inside the marked
GitHub-only block; generated HTML must keep using local assets. Preserve accurate
role/deadline/security limits when reorganizing introductory material. Record a
poster generation prompt and update the canonical docs/image.png, never a sibling image.

Do not latch HTTP outcome uncertainty as a terminal delivery error: reconciliation
of verified non-acceptance resumes the remaining budget without a generic reset.
Keep `http_accepted` post-send uncertainty on `halt` until `relay resolve`; only
verified pre-connect DNS/dial/proxy/TLS failures classify as retryable
`RELAY_UNREACHABLE`. Separate `scan_retry_limit` (supporting `-1` unlimited
backoff with matching state-validation bounds) and `delivery_retry_limit` with
`retry_limit` fallback; retry transient local `BUSY`/`SCAN_TIMEOUT` scans
without relaxing delivery retries. Decouple relay operational tuning and explicit
`proxy_url` from `ConsumerDigest` while preserving v0.4.0 in-place migration
(`legacy_consumer`), historical batch IDs, receipts, single-hard-link lock
checks (`st.Nlink == 1`), and never-attempted expiry semantics. Unlink stale
Unix sockets only after `ECONNREFUSED` plus inode re-verification; report the
first failing path and reason in `UNSAFE_PATH`. Persist sanitized `reply_failure`
(`phase`, `code`, numeric `upstream_errcode`) without weakening at-most-once
reply enforcement.

Check real upstream connectivity through existing operator `status.connected`
instead of adding fields to `WatchMetadata`. Base queue urgency alerts on the
earliest `reply_expires_at` (clamped for short policies down to 10s) and use
edge-triggered FIFO outbox delivery (`relay check` / `relay notify`) without
exposing `WECOM_CHAT_*` env vars to notification exec handlers. Keep
`wecom-chat.service` stopped on exit 11 (`CONNECTION_DISPLACED`) while allowing
bounded crash restarts (`Restart=always`, `RestartPreventExitStatus=3 4 5 6 10 11`).
Keep `connect` strictly offline by default (no WebSocket subscribe during setup),
back named client contexts with `agent-cli-kit/config` alongside legacy `config
example`/`config validate`, keep top-level `status` querying the broker directly,
and share `broker.lock`, strict `0700`/`0750` directories and dual sockets
between unified `serve` and `broker serve`.

Preview and validate setup conflicts before writing operator files. Serialize concurrent broker and relay notices to the command writer. A monitor preview must preserve the outbox and must never run its delivery handler.
