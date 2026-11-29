## wecom-chat-cli relay notify

Drain queued listener alert and recovery events in FIFO order

### Synopsis

Deliver immutable edge notification events queued by `relay check --outbox`
in strict sequence order. Each event file is removed only after delivery
succeeds; on failure, draining stops immediately so no alert or recovery
is dropped or reordered. With --exec, each event's sanitized JSON is piped
to stdin of the fixed executable (arguments after -- are forwarded).

```
wecom-chat-cli relay notify [-- ARGS...] [flags]
```

### Examples

```
  wecom-chat-cli relay notify --allow-writes --outbox /var/lib/wecom-chat-health-relay/outbox --lock /run/wecom-chat-notify-relay/notify.lock --exec /usr/bin/logger -- --priority daemon.err --tag wecom-chat-alert
```

### Options

```
      --exec string             Fixed absolute executable invoked once per queued event with JSON on stdin
      --exec-timeout duration   Per-event execution deadline for --exec (1ms–2m) (default 30s)
  -h, --help                    help for notify
      --lock string             Lock file path outside --outbox (defaults to <parent>/.notify.lock)
      --max-events int          Maximum queued events to drain in one run (1–1000) (default 100)
      --outbox string           Private FIFO directory written by relay check --outbox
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
