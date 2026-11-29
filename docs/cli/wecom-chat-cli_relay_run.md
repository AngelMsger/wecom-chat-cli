## wecom-chat-cli relay run

Trusted service: deliver nonempty metadata batches without a model

### Synopsis

Collect pending references over the operator socket into a durable private queue.
Empty scans send nothing. explicit_ack requires an exact batch acknowledgment;
http_accepted accepts only HTTP 200, never processing completion. Pre-connect
dial/DNS/TLS failures are retryable within delivery_retry_limit; post-send
unknown outcomes stop until relay resolve. scan_retry_limit (-1 for unlimited
steady-state backoff) and delivery_retry_limit override retry_limit independently.
No grants, reply approvals or message bodies are sent.
The receiver must use a trusted supervisor to issue one grant per live event.

```
wecom-chat-cli relay run [flags]
```

### Options

```
      --config string       Private fixed-destination relay JSON (required)
      --duration duration   Optional maximum service session duration (0 runs continuously until interrupted)
  -h, --help                help for run
      --interval duration   Minimum local broker scan interval, 1s..1m (default 1s)
      --max-batches int     Optional maximum acknowledged or HTTP-accepted batches in this session (0 for unlimited)
      --replay              Replay retained pending work only when creating new state; default starts quietly now
      --retry-failed        Explicitly reset retry budgets after repair; never replays an unknown outcome
      --retry-scan          Resume a repaired scan with a fresh scan allowance while preserving delivery attempts
      --state string        Durable JSON queue in an existing private service-owned directory (required)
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
