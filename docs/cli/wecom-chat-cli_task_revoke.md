## wecom-chat-cli task revoke

Operator: revoke a task grant and prevent pending sends

```
wecom-chat-cli task revoke [flags]
```

### Options

```
      --event string   Event whose task must be revoked
  -h, --help           help for revoke
      --yes            Confirm revocation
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

* [wecom-chat-cli task](wecom-chat-cli_task.md)	 - Issue or consume single-event worker grants
