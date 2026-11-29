## wecom-chat-cli relay check

Check one expected systemd relay listener and queue edge-triggered alert events

### Synopsis

Read-only host probe for one expected systemd relay service. Evaluates unit
liveness, local sender state (including reply_expires_at queue urgency), and
— when operator --socket, --bot-id, and --deployment (or a named context) are
supplied — real broker WebSocket connectivity via operator `status.connected`.
Exits 0 when healthy, 11 (LISTENER_UNHEALTHY) when unhealthy, and other non-zero
codes only on probe errors. With --alert-state and --outbox, immutable events
are queued only on threshold crossing, escalation, and genuine recovery.

```
wecom-chat-cli relay check [flags]
```

### Examples

```
  wecom-chat-cli relay check --single --socket /run/wecom-chat-operator/bridge.sock --bot-id BOT_ID --deployment support
  wecom-chat-cli relay check --single --allow-writes --alert-state /var/lib/wecom-chat-health-relay/probe-state.json --outbox /var/lib/wecom-chat-health-relay/outbox
```

### Options

```
      --alert-state string                Private probe-state.json file for edge-triggered incident deduplication and recovery tracking
      --expiry-lead duration              Warn before earliest queued reply_expires_at (clamped to half TTL for short policies) (default 30s)
      --freshness-threshold duration      Freshness alert threshold for active listeners (scan_stale, and default for scan_outage) (default 10m0s)
      --grace duration                    Monitor scheduling grace used for scan cycle floor and delivery stall bound (default 30s)
      --hard-failure-threshold duration   Optional delay before alerting on hard failures (0 alerts on first observation)
  -h, --help                              help for check
      --instance string                   Expected relay instance name (alphanumeric, _, -; defaults to 'default' with --single)
      --interval duration                 Minimum scan interval floor (default 5s)
      --outage duration                   Optional sustained scan-failure threshold override (0 inherits --freshness-threshold)
      --outbox string                     Private FIFO directory for immutable edge notification events (requires --alert-state)
      --paused                            Expect the relay service to be deliberately inactive
      --queue-age duration                Maximum allowed age of queued events before alerting (default 1m0s)
      --queue-limit int                   Fallback queue capacity when absent from relay state (default 1000)
      --scan-timeout duration             Single scan request deadline used for scan cycle floor (default 35s)
      --single                            Check standalone wecom-chat-relay.service and /var/lib/wecom-chat-relay/state.json
      --startup duration                  Startup and initial baseline deadline (default 2m0s)
      --state string                      Optional private relay state.json path override
      --unit string                       Optional systemd unit name override
```

### Options inherited from parent commands

```
      --allow-writes         Permit this invocation's mutation; grants no server authority
      --bot-id string        Expected bot ID from the operator (or WECOM_CHAT_BOT_ID)
      --config-dir string    Client/profile directory override (or WECOM_CHAT_CONFIG)
      --deployment string    Expected deployment name from the operator (or WECOM_CHAT_DEPLOYMENT)
      --dry-run              Validate a write without state changes or remote sends
      --format string        Output: json or ndjson (trust fields cannot be removed) (default "json")
      --socket string        Absolute worker or trusted operator Unix socket path (or WECOM_CHAT_SOCKET)
      --use-context string   Select a named client context (or WECOM_CHAT_CONTEXT)
```

### SEE ALSO

* [wecom-chat-cli relay](wecom-chat-cli_relay.md)	 - Deliver pending references, monitor listener health, and track acceptance separately from processing
