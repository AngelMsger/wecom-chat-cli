# WeCom Chat CLI

Built for agents. Designed for humans.

The npm package installs the native WeCom smart-bot CLI for Linux/macOS on amd64
or arm64. The installer requires the matching GitHub Release's SHA-256 checksum.
The runtime launcher never downloads code implicitly.

Install the released package in a trusted setup session:

```sh
npm install -g @angelmsger/wecom-chat-cli@0.6.1
wecom-chat-cli skill install
wecom-chat-cli auth guide
wecom-chat-cli config example
```

Version 0.6.1 upgrades `agent-cli-kit` to `v0.10.0` (Linux/Unix Secret Service
probing and `0600` credentials-file fallback) and embeds companion Skill 0.6.0
in the native binary.
A Grok HTTP acceptance is not processing completion; the trusted host still owns
single-event task provisioning and independent reply review.

Provision the broker, isolated worker and separate operator review path using the
[operator guide](https://angelmsger.github.io/wecom-chat-cli/guide.html).
The broker alone receives bot credentials. Conversation workers receive one
short-lived task grant; they cannot select a recipient or approve their own draft.

After upgrading, run `wecom-chat-cli skill install` in the trusted setup session
to refresh the managed guide, then reload the worker context. Check alignment with
`wecom-chat-cli skill status`. The package also includes the matching `SKILL.md`.
