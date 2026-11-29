## wecom-chat-cli connect

Offline operator setup: validate and save profile, broker policy, optional relay config, and named context

### Synopsis

Validate and persist Chat broker/relay configuration offline without opening a
WeCom WebSocket subscription (preventing accidental displacement of an already
connected bot on another host or existing `broker serve`). Writes profile.yaml,
broker.json, optional relay.json, and a named operator context in config.yaml.
If WECOM_CHAT_BOT_SECRET is present (or entered in a TTY without --no-save-secret),
stores the Secret in the user credential store. Starting `serve` (or `broker serve`)
is what explicitly opens WeCom's exclusive long connection.

```
wecom-chat-cli connect [flags]
```

### Examples

```
  wecom-chat-cli connect --bot-id BOT_ID --deployment support --allow-user alice
  wecom-chat-cli connect --bot-id BOT_ID --deployment support --allow-user alice --webhook-url https://... --webhook-token-env GROK_ROUTINE_SENDER_KEY
```

### Options

```
      --allow-group stringArray    Allowlisted WeCom group chat ID (repeat for multiple)
      --allow-user stringArray     Allowlisted WeCom user ID (repeat for multiple)
      --context string             Named client context to create/update (defaults to normalized deployment)
      --data-dir string            Optional private data directory override for state and sockets
      --delivery-mode string       Optional relay contract: http_accepted (default when webhook-url set) or explicit_ack
  -h, --help                       help for connect
      --no-save-secret             Do not read or store WECOM_CHAT_BOT_SECRET in the credential store
      --overwrite                  Replace an existing standalone configuration or conflicting profile or context coordinates
      --proxy string               Optional explicit relay webhook proxy URL (http/https/socks5/socks5h)
      --reply-mode string          Reply policy: disabled, review (default), or template (default "review")
      --webhook-token-env string   Environment variable name holding the webhook Bearer token
      --webhook-url string         Optional fixed relay destination URL (HTTPS or loopback HTTP)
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
