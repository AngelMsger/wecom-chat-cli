## wecom-chat-cli relay status

Read local delivery counts, timestamps and failure causes; this does not probe process liveness

```
wecom-chat-cli relay status [flags]
```

### Options

```
      --batch-id string         Inspect a specific retained delivery or supervisor claim
      --consumer-state string   Private supervisor-owned processing state; mutually exclusive with --state
  -h, --help                    help for status
      --state string            Private sender-owned relay state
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
