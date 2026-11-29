## wecom-chat-cli config

Inspect operator policy and manage named client contexts

```
wecom-chat-cli config [flags]
```

### Options

```
  -h, --help   help for config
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
* [wecom-chat-cli config delete-context](wecom-chat-cli_config_delete-context.md)	 - delete-context in the local client context file
* [wecom-chat-cli config example](wecom-chat-cli_config_example.md)	 - Print a deny-by-default operator policy
* [wecom-chat-cli config get-contexts](wecom-chat-cli_config_get-contexts.md)	 - List named Chat client contexts
* [wecom-chat-cli config path](wecom-chat-cli_config_path.md)	 - Show the local client context configuration path
* [wecom-chat-cli config set-context](wecom-chat-cli_config_set-context.md)	 - Save an offline named client context without credentials or broker policy changes
* [wecom-chat-cli config use-context](wecom-chat-cli_config_use-context.md)	 - use-context in the local client context file
* [wecom-chat-cli config validate](wecom-chat-cli_config_validate.md)	 - Validate a protected operator policy offline
