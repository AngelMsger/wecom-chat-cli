## wecom-chat-cli serve

Orchestrate the configured Chat broker and optional durable metadata relay

### Synopsis

Start the Chat smart-bot broker from profile.yaml (created by `connect`),
preserving strict directory permissions, separate agent/operator sockets,
and the same state broker.lock used by `broker serve`. When webhook delivery
is configured, orchestrates the durable metadata relay in tandem (keeping
http_accepted uncertain outcomes on halt until `relay resolve`).
Use top-level `wecom-chat-cli status` to inspect live broker connectivity.

```
wecom-chat-cli serve [flags]
```

### Examples

```
  wecom-chat-cli serve --dry-run
  wecom-chat-cli serve
  wecom-chat-cli status
```

### Options

```
  -h, --help                help for serve
      --interval duration   Relay watch poll interval when webhook delivery is enabled (1s..1m) (default 5s)
      --no-relay            Run only the broker even when webhook delivery is configured in profile.yaml
      --retry-failed        Reset a verified terminal relay delivery failure (never clears unknown outcomes)
      --retry-scan          Reset a blocked relay scan state without changing delivery attempts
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

* [wecom-chat-cli](wecom-chat-cli.md)	 - Isolate agents from untrusted WeCom smart-bot conversations
