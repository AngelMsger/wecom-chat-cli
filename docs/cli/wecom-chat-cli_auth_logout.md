## wecom-chat-cli auth logout

Remove a saved Bot Secret from the user credential store

### Synopsis

Idempotently removes a Bot Secret saved by `connect` from the OS credential store while preserving profile.yaml, broker.json, config.yaml, and ledgers.

```
wecom-chat-cli auth logout [flags]
```

### Options

```
  -h, --help   help for logout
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

* [wecom-chat-cli auth](wecom-chat-cli_auth.md)	 - Read credential provisioning guidance and manage saved operator secrets
