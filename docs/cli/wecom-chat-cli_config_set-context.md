## wecom-chat-cli config set-context

Save an offline named client context without credentials or broker policy changes

```
wecom-chat-cli config set-context NAME [flags]
```

### Options

```
      --activate            Make this context current
      --bot-id string       Expected broker bot ID
      --deployment string   Expected broker deployment name
  -h, --help                help for set-context
      --overwrite           Replace conflicting saved context coordinates
      --socket string       Canonical worker or operator Unix socket path (<=100 bytes)
```

### Options inherited from parent commands

```
      --allow-writes         Permit this invocation's mutation; grants no server authority
      --config-dir string    Client/profile directory override (or WECOM_CHAT_CONFIG)
      --dry-run              Validate a write without state changes or remote sends
      --format string        Output: json or ndjson (trust fields cannot be removed) (default "json")
      --use-context string   Select a named client context (or WECOM_CHAT_CONTEXT)
```

### SEE ALSO

* [wecom-chat-cli config](wecom-chat-cli_config.md)	 - Inspect operator policy and manage named client contexts
