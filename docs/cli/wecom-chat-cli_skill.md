## wecom-chat-cli skill

Install and inspect the bundled companion Skill

```
wecom-chat-cli skill [flags]
```

### Options

```
  -h, --help   help for skill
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
* [wecom-chat-cli skill install](wecom-chat-cli_skill_install.md)	 - Install or refresh wecom-chat/SKILL.md in the selected agent directories
* [wecom-chat-cli skill path](wecom-chat-cli_skill_path.md)	 - List selected Skill destinations and installation state
* [wecom-chat-cli skill show](wecom-chat-cli_skill_show.md)	 - Print the embedded companion Skill
* [wecom-chat-cli skill status](wecom-chat-cli_skill_status.md)	 - Compare loaded, installed and embedded Skill versions
